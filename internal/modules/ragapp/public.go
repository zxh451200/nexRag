package ragapp

import (
	"encoding/json"
	"html"
	"strings"
)

// publicHTML 生成自包含的公开对话页（原生 JS，无外部依赖）。
// 参数 query 用 json 注入，避免注入到脚本里；页面用 location.pathname 推出 ask 接口地址。
func publicHTML(app *App) string {
	title := html.EscapeString(strings.TrimSpace(app.Name))
	if title == "" {
		title = "AI 助手"
	}
	greeting := strings.TrimSpace(app.Greeting)
	if greeting == "" {
		greeting = "您好，请问有什么可以帮您？"
	}
	brand := normalizeBrandColor(app.BrandColor)
	if brand == "" {
		brand = "#2563eb"
	}
	logo := strings.TrimSpace(app.BrandLogoURL)
	cfg, _ := json.Marshal(map[string]string{"greeting": greeting, "title": strings.TrimSpace(app.Name)})
	page := htmlHead(title, brand) + "<body>" + htmlBody(title, logo, app.HideBranding) + htmlScript(string(cfg)) + "</body></html>"
	return page
}

func htmlHead(title, brand string) string {
	return "<!doctype html>\n<html lang=\"zh-CN\">\n<head>\n" +
		"<meta charset=\"utf-8\">\n" +
		"<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n" +
		"<title>" + title + "</title>\n" +
		"<style>" +
		":root{--brand:" + brand + "}" +
		"*{box-sizing:border-box}html,body{height:100%}body{margin:0;font:14px/1.6 -apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC','Microsoft YaHei',sans-serif;background:#f6f7f9;color:#1f2329;display:flex;flex-direction:column}" +
		"header{padding:14px 16px;background:#fff;border-bottom:1px solid #e5e7eb;font-weight:600;display:flex;align-items:center;gap:8px}" +
		"header img{height:24px;width:24px;object-fit:contain;border-radius:4px}" +
		"#msgs{flex:1;overflow-y:auto;padding:16px;display:flex;flex-direction:column;gap:12px}" +
		".m{max-width:82%;padding:10px 12px;border-radius:12px;white-space:pre-wrap;word-break:break-word}" +
		".user{align-self:flex-end;background:var(--brand);color:#fff;border-bottom-right-radius:4px}" +
		".ai{align-self:flex-start;background:#fff;border:1px solid #e5e7eb;border-bottom-left-radius:4px}" +
		".cite{margin-top:8px;padding-top:8px;border-top:1px dashed #e5e7eb;font-size:12px;color:#6b7280}" +
		".cite b{color:#374151}" +
		"form{display:flex;gap:8px;padding:12px 16px;background:#fff;border-top:1px solid #e5e7eb}" +
		"textarea{flex:1;resize:none;min-height:44px;max-height:120px;padding:10px 12px;border:1px solid #d1d5db;border-radius:10px;font:inherit}" +
		"button{min-width:64px;min-height:44px;padding:0 16px;border:0;border-radius:10px;background:var(--brand);color:#fff;font:inherit;cursor:pointer}" +
		"button[disabled]{opacity:.5;cursor:not-allowed}" +
		".brandby{padding:6px 16px;text-align:center;font-size:11px;color:#9ca3af;background:#f6f7f9}" +
		"</style>\n</head>\n"
}

func htmlBody(title, logo string, hideBranding bool) string {
	header := "<header>"
	if logo != "" {
		header += "<img src=\"" + html.EscapeString(logo) + "\" alt=\"\">"
	}
	header += title + "</header>\n"
	foot := ""
	if !hideBranding {
		foot = "<footer class=\"brandby\">由 nexRAG 提供</footer>\n"
	}
	return header +
		"<main id=\"msgs\"></main>\n" +
		"<form id=\"ask\">\n" +
		"<textarea id=\"q\" rows=\"1\" placeholder=\"输入你的问题…\" aria-label=\"问题\"></textarea>\n" +
		"<button id=\"send\" type=\"submit\">发送</button>\n" +
		"</form>\n" + foot
}

func htmlScript(cfgJSON string) string {
	return "<script>\n(function(){\n" +
		"var CFG = " + cfgJSON + ";\n" +
		"var msgs = document.getElementById('msgs');\n" +
		"var form = document.getElementById('ask');\n" +
		"var q = document.getElementById('q');\n" +
		"var send = document.getElementById('send');\n" +
		"var path = location.pathname;\n" +
		"while (path.length && path.charAt(path.length-1) === '/') { path = path.slice(0, -1); }\n" +
		"var ASK = path + '/ask';\n" +
		"function add(role, text){ var d=document.createElement('div'); d.className='m '+role; d.textContent=text; msgs.appendChild(d); msgs.scrollTop=msgs.scrollHeight; return d; }\n" +
		"function citations(box, list){ if(!list || !list.length){ return; } var c=document.createElement('div'); c.className='cite'; for(var i=0;i<list.length;i++){ var item=document.createElement('div'); item.textContent='['+(i+1)+'] '+(list[i].content||''); c.appendChild(item); } box.appendChild(c); msgs.scrollTop=msgs.scrollHeight; }\n" +
		"function render(box, ans, cites){ box.textContent = ans || ''; citations(box, cites); }\n" +
		"add('ai', CFG.greeting);\n" +
		"form.addEventListener('submit', function(e){ e.preventDefault(); send(); });\n" +
		"function send(){\n" +
		"  var text = q.value.trim(); if(!text){ return; }\n" +
		"  q.value=''; add('user', text); var box = add('ai', '思考中…'); send.disabled = true;\n" +
		"  fetch(ASK + '?stream=1', { method:'POST', headers:{'Content-Type':'application/json'}, body: JSON.stringify({question:text}) })\n" +
		"    .then(function(res){\n" +
		"      if(res.ok && res.body && (res.headers.get('Content-Type')||'').indexOf('text/event-stream') >= 0){ return readStream(res, box); }\n" +
		"      return res.json().then(function(b){\n" +
		"        if(b && b.code === 0 && b.data){ render(box, b.data.answer, b.data.citations); }\n" +
		"        else { box.textContent = '出错了：' + ((b && b.message) || ('HTTP ' + res.status)); }\n" +
		"      });\n" +
		"    })\n" +
		"    .catch(function(err){ box.textContent = '出错了：' + err.message; })\n" +
		"    .then(function(){ send.disabled = false; });\n" +
		"}\n" +
		"function readStream(res, box){\n" +
		"  var reader = res.body.getReader(); var dec = new TextDecoder('utf-8'); var buf=''; var live=''; var final=''; var cites=[];\n" +
		"  box.textContent = '';\n" +
		"  function line(l){\n" +
		"    if(l.indexOf('data:') !== 0){ return; }\n" +
		"    var payload = l.slice(5).trim(); if(!payload){ return; }\n" +
		"    var o = JSON.parse(payload);\n" +
		"    if(o.delta){ live += o.delta; box.textContent = live; msgs.scrollTop = msgs.scrollHeight; }\n" +
		"    if(o.done){ final = o.answer || live; cites = o.citations || []; }\n" +
		"  }\n" +
		"  function pump(){\n" +
		"    return reader.read().then(function(r){\n" +
		"      if(r.done){ render(box, final || live, cites); return; }\n" +
		"      buf += dec.decode(r.value, {stream:true});\n" +
		"      var i;\n" +
		"      while((i = buf.indexOf('\\n')) >= 0){ var l = buf.slice(0, i); buf = buf.slice(i+1); if(l.charAt(l.length-1) === '\\r'){ l = l.slice(0,-1); } line(l); }\n" +
		"      return pump();\n" +
		"    });\n" +
		"  }\n" +
		"  return pump();\n" +
		"}\n" +
		"})();\n</script>\n"
}

// widgetJS 返回可嵌入任意站点的挂件脚本：注入悬浮按钮 + iframe（指向公开页）。
// 支持 /ragapps/public/widget.js 与 /ragapps/widget.js 两个路径；token 可来自 data-app-token /
// data-token / ?token=；base 可用 data-base-url 覆盖（默认从脚本 URL 推导）。
func widgetJS() string {
	return `(function(){
  'use strict';
  var s = document.currentScript;
  if(!s){ return; }
  var token = s.getAttribute('data-app-token') || s.getAttribute('data-token') || '';
  var src = s.src || '';
  var qi = src.indexOf('?');
  if(!token && qi >= 0){
    var parts = src.slice(qi + 1).split('&');
    for(var i = 0; i < parts.length; i++){
      var kv = parts[i].split('=');
      if(kv[0] === 'token'){ token = decodeURIComponent(kv[1] || ''); }
    }
  }
  if(!token){ return; }
  var base = s.getAttribute('data-base-url') || '';
  if(!base){
    base = src;
    if(qi >= 0){ base = base.slice(0, qi); }
    var cut = base.indexOf('/ragapps/');
    if(cut >= 0){ base = base.slice(0, cut); }
  }
  base = base.replace(/\/+$/, '');
  var title = s.getAttribute('data-title') || 'AI 助手';
  var left = s.getAttribute('data-position') === 'left';
  var brand = (s.getAttribute('data-brand-color') || '').trim();
  if(brand && brand.charAt(0) !== '#'){ brand = '#' + brand; }
  if(!/^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/.test(brand)){ brand = '#2563eb'; }
  if(window.__nexragWidget){ return; }
  window.__nexragWidget = true;
  var style = document.createElement('style');
  style.textContent = '#nexrag-fab{position:fixed;inset-inline-' + (left ? 'start' : 'end') + ':20px;inset-block-end:20px;width:56px;height:56px;border-radius:50%;border:0;background:' + brand + ';color:#fff;font-size:22px;cursor:pointer;box-shadow:0 6px 20px rgba(0,0,0,.25);z-index:2147483647}#nexrag-box{position:fixed;inset-inline-' + (left ? 'start' : 'end') + ':20px;inset-block-end:88px;width:380px;max-width:calc(100vw - 40px);height:560px;max-height:calc(100vh - 120px);border:1px solid #e5e7eb;border-radius:14px;overflow:hidden;box-shadow:0 12px 40px rgba(0,0,0,.28);background:#fff;display:none;z-index:2147483647}#nexrag-box iframe{width:100%;height:100%;border:0}@media(max-width:640px){#nexrag-box{inset-inline-start:12px;inset-inline-end:12px;width:auto;height:70vh;max-height:none}}';
  document.head.appendChild(style);
  var box = document.createElement('div'); box.id = 'nexrag-box';
  var frame = document.createElement('iframe'); frame.src = base + '/ragapps/public/' + encodeURIComponent(token); frame.setAttribute('title', title); box.appendChild(frame);
  var fab = document.createElement('button'); fab.id = 'nexrag-fab'; fab.type = 'button'; fab.setAttribute('aria-label', title); fab.setAttribute('aria-expanded', 'false'); fab.textContent = '💬';
  fab.addEventListener('click', function(){
    var open = box.style.display !== 'block';
    box.style.display = open ? 'block' : 'none';
    fab.setAttribute('aria-expanded', String(open));
  });
  document.addEventListener('keydown', function(e){ if(e.key === 'Escape'){ box.style.display = 'none'; fab.setAttribute('aria-expanded', 'false'); } });
  document.body.appendChild(box); document.body.appendChild(fab);
})();`
}
