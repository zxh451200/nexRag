// Package raggraph 是 native GraphRAG 的轻量实现：从 native 引擎分块启发式抽取实体/关系，
// 落库后用于「1-hop 图扩展检索」（把邻居实体名追加为额外检索查询）。
// 不做社区发现 / 全局摘要 / 多跳路径规划；RAGFlow 等外部引擎的图谱由引擎侧负责。
package raggraph

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"gorm.io/gorm"

	"nextrag--git/core/database"
	"nextrag--git/pkg/idgen"
)

// Entity 对应表 biz_rag_graph_entity。
type Entity struct {
	database.TenantModel
	KBID     idgen.ID `gorm:"column:kb_id"`
	Name     string   `gorm:"column:name"`
	Norm     string   `gorm:"column:norm"`
	Type     string   `gorm:"column:type"`
	Mentions int      `gorm:"column:mentions"`
}

func (Entity) TableName() string { return "biz_rag_graph_entity" }

// Relation 对应表 biz_rag_graph_relation（无向共现关系）。
type Relation struct {
	database.TenantModel
	KBID       idgen.ID `gorm:"column:kb_id"`
	SourceNorm string   `gorm:"column:source_norm"`
	TargetNorm string   `gorm:"column:target_norm"`
	SourceName string   `gorm:"column:source_name"`
	TargetName string   `gorm:"column:target_name"`
	Relation   string   `gorm:"column:relation"`
	Weight     int      `gorm:"column:weight"`
}

func (Relation) TableName() string { return "biz_rag_graph_relation" }

// ErrNotNative 表示知识库没有可读取的 native 分块（外部引擎无法在控制面建图）。
var ErrNotNative = errors.New("graph: knowledge base has no readable native chunks")

// BuildResult 是一次建图统计。
type BuildResult struct {
	Chunks    int `json:"chunks"`
	Entities  int `json:"entities"`
	Relations int `json:"relations"`
}

// Stats 是图规模统计。
type Stats struct {
	Entities  int64 `json:"entities"`
	Relations int64 `json:"relations"`
}

// EntityQuery 是实体列表查询。
type EntityQuery struct {
	KBID     idgen.ID
	Keyword  string
	Page     int
	PageSize int
}

// RelationQuery 是关系列表查询。
type RelationQuery struct {
	KBID     idgen.ID
	Page     int
	PageSize int
}

// BuildKB 重建某知识库的实体/关系（仅 native 引擎分块）。
func BuildKB(ctx context.Context, db *gorm.DB, kbID idgen.ID, datasetID string) (*BuildResult, error) {
	dsID, err := strconv.ParseInt(strings.TrimSpace(datasetID), 10, 64)
	if err != nil || dsID == 0 {
		return nil, ErrNotNative
	}
	var rows []struct {
		Content string `gorm:"column:content"`
	}
	if err := db.WithContext(ctx).Table("biz_rag_engine_chunk").
		Select("content").
		Where("dataset_id = ? AND enabled = ?", dsID, true).
		Order("id ASC").Limit(2000).Scan(&rows).Error; err != nil {
		return nil, err
	}
	counts := map[string]int{}
	display := map[string]string{}
	relations := map[[2]string]int{}
	for _, r := range rows {
		ex := Extract(r.Content)
		for norm, n := range ex.Counts {
			counts[norm] += n
			if display[norm] == "" {
				display[norm] = ex.Display[norm]
			}
		}
		for pair, w := range ex.Relations {
			relations[pair] += w
		}
	}
	res := &BuildResult{Chunks: len(rows), Entities: len(counts), Relations: len(relations)}
	if len(counts) == 0 {
		if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("kb_id = ?", int64(kbID)).Delete(&Entity{}).Error; err != nil {
				return err
			}
			return tx.Where("kb_id = ?", int64(kbID)).Delete(&Relation{}).Error
		}); err != nil {
			return nil, err
		}
		return res, nil
	}
	entities := make([]Entity, 0, len(counts))
	for norm, n := range counts {
		id, ierr := idgen.Next()
		if ierr != nil {
			return nil, ierr
		}
		entities = append(entities, Entity{KBID: kbID, Name: display[norm], Norm: norm, Type: "term", Mentions: n})
		entities[len(entities)-1].ID = id
	}
	rels := make([]Relation, 0, len(relations))
	for pair, w := range relations {
		id, ierr := idgen.Next()
		if ierr != nil {
			return nil, ierr
		}
		rels = append(rels, Relation{
			KBID: kbID, SourceNorm: pair[0], TargetNorm: pair[1],
			SourceName: display[pair[0]], TargetName: display[pair[1]],
			Relation: "co_occurs", Weight: w,
		})
		rels[len(rels)-1].ID = id
	}
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("kb_id = ?", int64(kbID)).Delete(&Entity{}).Error; err != nil {
			return err
		}
		if err := tx.Where("kb_id = ?", int64(kbID)).Delete(&Relation{}).Error; err != nil {
			return err
		}
		if len(entities) > 0 {
			if err := tx.CreateInBatches(&entities, 200).Error; err != nil {
				return err
			}
		}
		if len(rels) > 0 {
			if err := tx.CreateInBatches(&rels, 200).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return res, nil
}

// Purge 删除一批知识库的图谱数据（知识库删除时调用，避免孤立实体/关系残留）。
func Purge(ctx context.Context, db *gorm.DB, kbIDs []idgen.ID) error {
	if len(kbIDs) == 0 {
		return nil
	}
	ids := make([]int64, len(kbIDs))
	for i, id := range kbIDs {
		ids[i] = int64(id)
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("kb_id IN ?", ids).Delete(&Relation{}).Error; err != nil {
			return err
		}
		return tx.Where("kb_id IN ?", ids).Delete(&Entity{}).Error
	})
}

// GetStats 返回知识库图规模。
func GetStats(ctx context.Context, db *gorm.DB, kbID idgen.ID) (*Stats, error) {
	var e, r int64
	if err := db.WithContext(ctx).Model(&Entity{}).Where("kb_id = ?", int64(kbID)).Count(&e).Error; err != nil {
		return nil, err
	}
	if err := db.WithContext(ctx).Model(&Relation{}).Where("kb_id = ?", int64(kbID)).Count(&r).Error; err != nil {
		return nil, err
	}
	return &Stats{Entities: e, Relations: r}, nil
}

// ListEntities 分页实体。
func ListEntities(ctx context.Context, db *gorm.DB, q EntityQuery) ([]Entity, int64, error) {
	base := db.WithContext(ctx).Model(&Entity{}).Where("kb_id = ?", int64(q.KBID))
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		base = base.Where("name LIKE ?", "%"+kw+"%")
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, size := q.Page, q.PageSize
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	var rows []Entity
	if err := base.Order("mentions DESC, id ASC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ListRelations 分页关系。
func ListRelations(ctx context.Context, db *gorm.DB, q RelationQuery) ([]Relation, int64, error) {
	base := db.WithContext(ctx).Model(&Relation{}).Where("kb_id = ?", int64(q.KBID))
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, size := q.Page, q.PageSize
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	var rows []Relation
	if err := base.Order("weight DESC, id ASC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ExpandQueries 用问题中命中的实体找 1-hop 邻居，返回可追加的检索查询（实体名）。
func ExpandQueries(ctx context.Context, db *gorm.DB, kbIDs []idgen.ID, question string, max int) []string {
	if len(kbIDs) == 0 || max <= 0 {
		return nil
	}
	ids := make([]int64, len(kbIDs))
	for i, id := range kbIDs {
		ids[i] = int64(id)
	}
	var ents []Entity
	if err := db.WithContext(ctx).Where("kb_id IN ?", ids).Limit(5000).Find(&ents).Error; err != nil {
		return nil
	}
	qnorm := Normalize(question)
	matched := map[string]bool{}
	for _, e := range ents {
		if len([]rune(e.Norm)) < 2 {
			continue
		}
		if strings.Contains(qnorm, e.Norm) {
			matched[e.Norm] = true
		}
	}
	if len(matched) == 0 {
		return nil
	}
	norms := make([]string, 0, len(matched))
	for n := range matched {
		norms = append(norms, n)
	}
	var rels []Relation
	if err := db.WithContext(ctx).
		Where("kb_id IN ? AND (source_norm IN ? OR target_norm IN ?)", ids, norms, norms).
		Order("weight DESC").Limit(200).Find(&rels).Error; err != nil {
		return nil
	}
	type cand struct {
		name   string
		weight int
	}
	cands := map[string]int{}
	for _, r := range rels {
		if matched[r.SourceNorm] && !matched[r.TargetNorm] && !strings.Contains(qnorm, r.TargetNorm) {
			cands[r.TargetName] += r.Weight
		}
		if matched[r.TargetNorm] && !matched[r.SourceNorm] && !strings.Contains(qnorm, r.SourceNorm) {
			cands[r.SourceName] += r.Weight
		}
	}
	list := make([]cand, 0, len(cands))
	for n, w := range cands {
		if strings.TrimSpace(n) != "" {
			list = append(list, cand{n, w})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].weight > list[j].weight })
	out := make([]string, 0, max)
	for _, c := range list {
		out = append(out, c.name)
		if len(out) >= max {
			break
		}
	}
	return out
}

// ---------- 启发式抽取 ----------

// Extraction 是一个分块的抽取结果。
type Extraction struct {
	Counts    map[string]int
	Display   map[string]string
	Relations map[[2]string]int
}

var enWordRe = regexp.MustCompile(`[A-Za-z][A-Za-z0-9_\-]{2,}`)

var cjkStop = map[string]bool{
	"我们": true, "你们": true, "他们": true, "这个": true, "那个": true, "这些": true, "那些": true,
	"以及": true, "或者": true, "如果": true, "因为": true, "所以": true, "但是": true, "并且": true,
	"可以": true, "需要": true, "进行": true, "使用": true, "支持": true, "包括": true, "主要": true,
	"相关": true, "内容": true, "问题": true, "文档": true, "知识": true, "系统": true, "平台": true,
	"一个": true, "一种": true, "通过": true, "对于": true, "关于": true, "根据": true, "按照": true,
	"以下": true, "如下": true, "其中": true, "然后": true, "同时": true, "已经": true, "没有": true,
	"负责": true, "提交": true, "处理": true, "完成": true, "提供": true, "查看": true, "选择": true,
}

var enStop = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "this": true, "that": true, "from": true,
	"are": true, "was": true, "were": true, "have": true, "has": true, "not": true, "you": true,
	"can": true, "will": true, "use": true, "using": true, "into": true, "than": true, "then": true,
	"documents": true, "document": true, "content": true, "system": true, "platform": true,
}

// Extract 从一段文本启发式抽取实体与同句共现关系：
//   - CJK 连续段生成 2..4 字 n-gram，按「至少出现在 2 个句子」筛选（避免整段长句被当成实体）；
//   - 英文按单词（长度 >=3），同样要求至少 2 次；
//   - 同一句内选中的实体两两形成 co_occurs 关系。
func Extract(text string) Extraction {
	out := Extraction{Counts: map[string]int{}, Display: map[string]string{}, Relations: map[[2]string]int{}}
	sentences := splitSentences(text)
	occ := make([]map[string]bool, len(sentences))
	for si, sentence := range sentences {
		seen := map[string]bool{}
		for _, run := range hanRuns(sentence) {
			rs := []rune(run)
			for n := 2; n <= 4; n++ {
				for i := 0; i+n <= len(rs); i++ {
					w := string(rs[i : i+n])
					if cjkStop[w] || allDigits(w) {
						continue
					}
					norm := Normalize(w)
					if len([]rune(norm)) < 2 || seen[norm] {
						continue
					}
					seen[norm] = true
					out.Counts[norm]++
					if out.Display[norm] == "" {
						out.Display[norm] = w
					}
				}
			}
		}
		for _, w := range enWordRe.FindAllString(sentence, -1) {
			lw := strings.ToLower(w)
			if enStop[lw] || allDigits(w) {
				continue
			}
			norm := Normalize(w)
			if len(norm) < 3 || seen[norm] {
				continue
			}
			seen[norm] = true
			out.Counts[norm]++
			if out.Display[norm] == "" {
				out.Display[norm] = w
			}
		}
		occ[si] = seen
	}
	// 只保留至少出现在 2 个句子的候选（短文本可能只有 1 句，则保留全部，至少可用于建图测试）。
	minCount := 2
	if len(sentences) == 1 {
		minCount = 1
	}
	keep := map[string]bool{}
	for norm, n := range out.Counts {
		if n >= minCount {
			keep[norm] = true
		}
	}
	// 词法 n-gram 会把长词的子串一起选出（如「报销流程」→「报销」「流程」「销流」）。
	// 若子串的出现次数不多于包含它的长词，说明它只是长词的一部分，丢掉以减少噪声；
	// 单句文本的 n-gram 全部只出现 1 次，长词更容易跨词边界，此时不做抑制。
	if minCount >= 2 {
		longs := make([]string, 0, len(keep))
		for norm := range keep {
			longs = append(longs, norm)
		}
		sort.SliceStable(longs, func(i, j int) bool { return len([]rune(longs[i])) > len([]rune(longs[j])) })
		for _, short := range longs {
			if !keep[short] {
				continue
			}
			for _, long := range longs {
				if long == short || !keep[long] {
					continue
				}
				if out.Counts[short] <= out.Counts[long] && strings.Contains(long, short) {
					delete(keep, short)
					break
				}
			}
		}
	}
	for norm := range out.Counts {
		if !keep[norm] {
			delete(out.Counts, norm)
			delete(out.Display, norm)
		}
	}
	for si := range sentences {
		norms := make([]string, 0, len(occ[si]))
		for norm := range occ[si] {
			if keep[norm] {
				norms = append(norms, norm)
			}
		}
		sort.SliceStable(norms, func(i, j int) bool {
			if len(norms[i]) != len(norms[j]) {
				return len(norms[i]) > len(norms[j]) // 优先保留更长的实体词
			}
			return norms[i] < norms[j]
		})
		if len(norms) > 12 {
			norms = norms[:12]
		}
		for i := 0; i < len(norms); i++ {
			for j := i + 1; j < len(norms); j++ {
				a, b := norms[i], norms[j]
				if a > b {
					a, b = b, a
				}
				out.Relations[[2]string{a, b}]++
			}
		}
	}
	return out
}

// splitSentences 按中英文句末标点切句；英文句点仅在后接空白 / 结尾时切分，
// 避免把 3.5、api.example.com 这类内容切碎。
func splitSentences(text string) []string {
	out := make([]string, 0, 8)
	var cur []rune
	rs := []rune(text)
	flush := func() {
		if s := strings.TrimSpace(string(cur)); s != "" {
			out = append(out, s)
		}
		cur = cur[:0]
	}
	for i, r := range rs {
		switch r {
		case '。', '！', '？', '；', '!', '?', ';', '\n', '\r':
			flush()
			continue
		case '.':
			next := rune(0)
			if i+1 < len(rs) {
				next = rs[i+1]
			}
			if next == 0 || unicode.IsSpace(next) {
				flush()
				continue
			}
		}
		cur = append(cur, r)
	}
	flush()
	return out
}

func hanRuns(s string) []string {
	out := make([]string, 0, 4)
	var cur []rune
	flush := func() {
		if len(cur) >= 2 {
			out = append(out, string(cur))
		}
		cur = cur[:0]
	}
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			cur = append(cur, r)
			continue
		}
		flush()
	}
	flush()
	return out
}

func allDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return s != ""
}

// Normalize 归一化实体名：小写、只保留字母/数字（CJK 保留）。
func Normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
