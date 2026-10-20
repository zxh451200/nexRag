-- 语音 ASR/TTS（nexRag）：语音服务配置 biz_rag_voice_profile。
-- api_key 加密存储（enc:v1:），读取时打码返回；同 kind 下 is_default 单选。
CREATE TABLE biz_rag_voice_profile (
  id BIGINT NOT NULL,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(255) NOT NULL DEFAULT '',
  kind VARCHAR(8) NOT NULL DEFAULT '',
  provider VARCHAR(32) NOT NULL DEFAULT '',
  base_url VARCHAR(255) NOT NULL DEFAULT '',
  model VARCHAR(128) NOT NULL DEFAULT '',
  voice VARCHAR(64) NOT NULL DEFAULT '',
  api_key TEXT,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  is_default BOOLEAN NOT NULL DEFAULT FALSE,
  created_at TIMESTAMP(3) NOT NULL,
  updated_at TIMESTAMP(3) NOT NULL,
  PRIMARY KEY (id)
);
CREATE INDEX idx_biz_rag_voice_profile_kind ON biz_rag_voice_profile (tenant_id, kind, enabled, is_default);