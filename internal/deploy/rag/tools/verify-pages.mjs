// verify-pages.mjs —— 前端逐页可视化联调（真实后端 + 真实 MySQL）。
// 由 verify-pages.ps1 编排调用；也可单独用：
//   RAGV_BASE=http://127.0.0.1:5173 RAGV_OUT=D:\...\data\rag-verify \
//   RAGV_CHROME="C:\Program Files\Google\Chrome\Application\chrome.exe" node verify-pages.mjs
// 依赖：playwright-core（仓库外安装即可），本机 Chrome/Edge。
import { chromium, firefox, webkit } from 'playwright-core';
import fs from 'node:fs';
import path from 'node:path';

const BASE = process.env.RAGV_BASE || 'http://127.0.0.1:5173';
const OUT = process.env.RAGV_OUT || 'data/rag-verify';
const CHROME = process.env.RAGV_CHROME || 'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe';
const BROWSER = (process.env.RAGV_BROWSER || 'chrome').toLowerCase();
const ROUTES = (process.env.RAGV_ROUTES || 'ragkb,ragdoc,ragchat,ragmodel,ragagent,ragorch,ragapp,ragapi,ragchannel,ragops,ragvoice,ragmemory').split(',').filter(Boolean);
const RAGV_USER = process.env.RAGV_USER || 'admin';
const RAGV_PASS = process.env.RAGV_PASS || 'Admin@12345';
const RAGV_TOKEN = process.env.RAGV_TOKEN || '';
const RAGV_REFRESH = process.env.RAGV_REFRESH || '';

const launchOpts = { headless: true };
if (BROWSER === 'edge') {
  launchOpts.channel = 'msedge';
} else if (fs.existsSync(CHROME)) {
  launchOpts.executablePath = CHROME;
}

async function dismissPopups(page) {
  for (let i = 0; i < 8; i++) {
    const d = page.locator('[role="dialog"]').first();
    if (!(await d.count()) || !(await d.isVisible().catch(() => false))) return;
    let clicked = false;
    for (const sel of ['button:has-text("全部已读")', 'button:has-text("我知道了")', 'button:has-text("知道了")', 'button[aria-label]']) {
      const el = page.locator('[role="dialog"] ' + sel).first();
      if ((await el.count()) && (await el.isVisible().catch(() => false))) { await el.click({ timeout: 3000 }).catch(() => {}); clicked = true; break; }
    }
    await page.waitForTimeout(600);
    if (!clicked) return;
  }
}

// 冷启动 vite 依赖预构建时 React 水合可能把已填的表单重置为空，提交必然 400（"用户名或密码错误"）。
// 这里先轮询直到输入值能被稳定写入并保持，再提交；并校验确实离开了登录页，否则重试。
async function fillStable(page, sel, val) {
  for (let i = 0; i < 12; i++) {
    await page.fill(sel, val).catch(() => {});
    const cur = await page.inputValue(sel).catch(() => '');
    if (cur === val) return true;
    await page.waitForTimeout(400);
  }
  return false;
}

async function login(page) {
  // 可选：RAGV_TOKEN 直接注入 token（绕过 UI 登录；多浏览器 / 防爆破验证码场景更稳）。
  if (RAGV_TOKEN) {
    await page.goto(BASE + '/', { waitUntil: 'domcontentloaded', timeout: 90000 });
    await page.evaluate(([a, r]) => {
      localStorage.setItem('nex-access-token', a);
      if (r) localStorage.setItem('nex-refresh-token', r);
    }, [RAGV_TOKEN, RAGV_REFRESH]);
    await page.goto(BASE + '/dashboard', { waitUntil: 'domcontentloaded', timeout: 90000 });
    await page.waitForTimeout(2500);
    return page.url();
  }
  // 首屏可能撞上 vite 依赖预构建（首次加载很慢）：给足超时并允许重试一次，避免误判为失败。
  let lastErr = null;
  for (let attempt = 1; attempt <= 3; attempt++) {
    try {
      await page.goto(BASE + '/', { waitUntil: 'domcontentloaded', timeout: 90000 });
      await page.waitForSelector('input[name="username"]', { timeout: 60000 });
      await fillStable(page, 'input[name="username"]', RAGV_USER);
      await fillStable(page, 'input[name="password"]', RAGV_PASS);
      await page.click('button[type="submit"]');
      await page.waitForFunction(() => !document.querySelector('input[name="password"]'), null, { timeout: 30000 }).catch(() => {});
      await page.waitForTimeout(2500);
      await dismissPopups(page);
      const url = page.url();
      if (url.indexOf('/login') < 0) return url;
      lastErr = new Error('登录未成功，仍在登录页: ' + url);
      console.log('  [login] 第 ' + attempt + ' 次未进入系统: ' + url);
      await page.waitForTimeout(2500);
    } catch (e) {
      lastErr = e;
      console.log('  [login] 第 ' + attempt + ' 次失败: ' + String(e && e.message).slice(0, 160));
      await page.waitForTimeout(2000);
    }
  }
  throw lastErr;
}

(async () => {
  fs.mkdirSync(OUT, { recursive: true });
  const browser = BROWSER === 'firefox'
    ? await firefox.launch({ headless: true })
    : BROWSER === 'webkit'
      ? await webkit.launch({ headless: true })
      : await chromium.launch(launchOpts);
  const page = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
  const consoleErrors = []; const failedReqs = []; const apiCalls = [];
  page.on('console', m => { if (m.type() === 'error') consoleErrors.push(m.text().slice(0, 300)); });
  page.on('requestfailed', r => failedReqs.push(r.url().replace(BASE, '') + ' :: ' + (r.failure() && r.failure().errorText)));
  page.on('response', r => { const u = r.url(); if (u.indexOf('/api/v1/') >= 0) apiCalls.push(r.status() + ' ' + u.replace(BASE, '')); });

  const loginAttempts = [];
  page.on('response', async r => {
    const u = r.url();
    if (u.indexOf('/auth/login') >= 0 && r.request().method() === 'POST') {
      let lb = '';
      try { lb = String(await r.text()).slice(0, 200); } catch (e) { lb = '(unreadable)'; }
      loginAttempts.push(r.status() + ' ' + lb);
    }
  });
  const afterLogin = await login(page);
  console.log('URL after login: ' + afterLogin);
  if (afterLogin.indexOf('/login') >= 0) console.log('  [login] 登录响应: ' + JSON.stringify(loginAttempts));

  const results = [];
  for (const r of ROUTES) {
    const before = apiCalls.length;
    try {
      await page.goto(BASE + '/' + r, { waitUntil: 'domcontentloaded', timeout: 45000 });
      await page.waitForTimeout(2500);
      // 等骨架屏消失再截图（ragchat 等页面首屏异步加载较慢，过早截图会拍到 skeleton，视觉基线不稳定）。
      await page.waitForFunction(() => !document.querySelector('.animate-pulse'), null, { timeout: 15000 }).catch(() => {});
      await dismissPopups(page);
      await page.waitForTimeout(800);
      const text = (await page.innerText('body')) || '';
      await page.screenshot({ path: path.join(OUT, r + '.png'), fullPage: true });
      const bad = /Internal Server Error|Unexpected Application Error|页面出错|Something went wrong/i.test(text);
      results.push({ route: r, textLen: text.length, bad, api: apiCalls.slice(before) });
    } catch (e) { results.push({ route: r, error: String(e.message).slice(0, 200) }); }
  }

  // 移动端视口视觉基线（默认开，RAGV_MOBILE=0 关闭）：逐页在手机视口（390x844）渲染并截图到 <route>-mobile.png。
  const mobileResults = [];
  if (process.env.RAGV_MOBILE !== '0') {
    await page.setViewportSize({ width: 390, height: 844 });
    for (const r of ROUTES) {
      try {
        await page.goto(BASE + '/' + r, { waitUntil: 'domcontentloaded', timeout: 45000 });
        await page.waitForTimeout(2000);
        await page.waitForFunction(() => !document.querySelector('.animate-pulse'), null, { timeout: 15000 }).catch(() => {});
        const text = (await page.innerText('body')) || '';
        await page.screenshot({ path: path.join(OUT, r + '-mobile.png'), fullPage: true });
        const bad = /Internal Server Error|Unexpected Application Error|页面出错|Something went wrong/i.test(text);
        // 移动端基本可用性：主内容非空 + 横向溢出量（仅记录，不作硬失败，作为基线）。
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth).catch(() => 0);
        mobileResults.push({ route: r, textLen: text.length, bad, overflow });
      } catch (e) { mobileResults.push({ route: r, error: String(e.message).slice(0, 200) }); }
    }
    await page.setViewportSize({ width: 1440, height: 900 });
  }

  // 交互联调：智能问答发一条提问（可选，RAGV_CHAT=1）
  let chat = null;
  if (process.env.RAGV_CHAT === '1') {
    try {
      await page.goto(BASE + '/ragchat', { waitUntil: 'domcontentloaded', timeout: 45000 });
      await page.waitForTimeout(2500);
      await dismissPopups(page);
      await page.locator('button:has-text("新会话")').first().click().catch(() => {});
      await page.waitForTimeout(1200);
      const kbName = process.env.RAGV_KB || '演示知识库';
      await page.locator('button:has-text("' + kbName + '")').first().click().catch(() => {});
      await page.waitForTimeout(700);
      const q = process.env.RAGV_Q || '报销流程是什么？';
      const ta = page.locator('textarea').first();
      await ta.fill(q);
      await ta.press('Enter');
      const before = (await page.innerText('body')).length;
      for (let i = 0; i < 40; i++) {
        await page.waitForTimeout(1500);
        const t = await page.innerText('body');
        if (t.length > before + 40 && i > 3) break;
      }
      await page.waitForTimeout(1500);
      const body = await page.innerText('body');
      fs.writeFileSync(path.join(OUT, 'chat-transcript.txt'), body, 'utf8');
      await page.screenshot({ path: path.join(OUT, 'ragchat-answer.png'), fullPage: true });
      let outcome = 'unknown';
      if (body.indexOf('无法作答') >= 0 || body.indexOf('未在知识库中找到') >= 0) outcome = 'refusal';
      else if (body.indexOf('引用') >= 0 || body.indexOf('未接入') >= 0 || body.length > before + 40) outcome = 'answer';
      chat = { question: q, kb: kbName, transcriptLen: body.length, outcome };
    } catch (e) { chat = { error: String(e.message).slice(0, 200) }; }
  }

  // 交互联调（可选，RAGV_UI=1）：触发器与归档管理界面（§26）
  let ui = null;
  if (process.env.RAGV_UI === '1') {
    ui = { triggers: {}, archive: {}, wizard: {} };
    const seen = new Set();
    page.on('response', r => {
      const u = r.url();
      if (u.indexOf('/api/v1/rag') >= 0) seen.add(r.request().method() + ' ' + u.replace(BASE, '').split('?')[0]);
    });
    // 直连后端登录，供清理界面测试产生的数据（dev server 已把 /api 代理到后端）
    let token = '';
    try {
      const lr = await fetch(BASE + '/api/v1/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ type: 'password', username: RAGV_USER, password: RAGV_PASS }),
      });
      token = ((await lr.json()).data || {}).accessToken || '';
    } catch (e) { /* 清理是尽力而为 */ }
    const apiCall = (method, p, body) => fetch(BASE + '/api/v1' + p, {
      method,
      headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) },
      body: body ? JSON.stringify(body) : undefined,
    });

    try {
      await page.goto(BASE + '/ragorch', { waitUntil: 'domcontentloaded', timeout: 45000 });
      await page.waitForTimeout(2000);
      await dismissPopups(page);
      await page.locator('button:has-text("触发器")').first().click({ timeout: 8000 });
      await page.waitForTimeout(1800);
      const list = page.locator('[role="dialog"]:has-text("工作流触发器")').first();
      ui.triggers.open = (await list.count()) > 0 && (await list.isVisible().catch(() => false));
      ui.triggers.newButton = (await list.locator('button:has-text("新建触发器")').count()) > 0;
      // 用界面新建一个触发器（名称 + 目标工作流）
      await list.locator('button:has-text("新建触发器")').first().click({ timeout: 8000 });
      await page.waitForTimeout(1400);
      const form = page.locator('[role="dialog"]').last();
      await form.locator('input').first().fill('E2E界面触发器');
      await form.locator('button[role="combobox"]').nth(1).click({ timeout: 8000 });
      await page.waitForTimeout(800);
      await page.locator('[role="option"]').first().click({ timeout: 8000 });
      await page.waitForTimeout(600);
      await form.locator('button:has-text("保存")').first().click({ timeout: 8000 });
      await page.waitForTimeout(2600);
      ui.triggers.createdRow = (await list.locator('text=E2E界面触发器').count().catch(() => 0)) > 0;
      await page.screenshot({ path: path.join(OUT, 'ragorch-triggers.png'), fullPage: true });
      // 手动触发第一条（真实 POST /ragorches/triggers/:id/fire）
      await list.locator('button[aria-label="手动触发"]').first().click({ timeout: 8000 }).catch(() => {});
      await page.waitForTimeout(2600);
      ui.triggers.fireOk = (await page.locator('text=触发成功').count().catch(() => 0)) > 0;
      // 触发记录（真实 GET /ragorches/triggers/:id/logs）
      await list.locator('button[aria-label="触发记录"]').first().click({ timeout: 8000 }).catch(() => {});
      await page.waitForTimeout(2200);
      ui.triggers.logs = await page.locator('[role="dialog"]:has-text("触发记录")').last().locator('text=success').count().catch(() => 0);
      await page.keyboard.press('Escape');
      await page.waitForTimeout(800);
      // 归档页签（真实 GET stats + POST run）
      await page.goto(BASE + '/ragchat', { waitUntil: 'domcontentloaded', timeout: 45000 });
      await page.waitForTimeout(2000);
      await dismissPopups(page);
      await page.locator('[role="tab"]:has-text("归档")').first().click({ timeout: 8000 });
      await page.waitForTimeout(2200);
      ui.archive.tab = (await page.locator('text=已归档会话').count().catch(() => 0)) > 0;
      await page.locator('button:has-text("执行归档")').first().click({ timeout: 8000 }).catch(() => {});
      await page.waitForTimeout(2600);
      ui.archive.runOk = (await page.locator('text=归档完成').count().catch(() => 0)) > 0;
      await page.screenshot({ path: path.join(OUT, 'ragchat-archive.png'), fullPage: true });
      // 场景模板「三步向导」（真实 GET /ragapps/templates + 模板卡片）
      await page.goto(BASE + '/ragapp', { waitUntil: 'domcontentloaded', timeout: 45000 });
      await page.waitForTimeout(2000);
      await dismissPopups(page);
      await page.locator('button:has-text("从模板创建")').first().click({ timeout: 8000 });
      await page.waitForTimeout(1600);
      const wiz = page.locator('[role="dialog"]:has-text("从场景模板创建应用")').last();
      ui.wizard.open = (await wiz.count()) > 0 && (await wiz.isVisible().catch(() => false));
      ui.wizard.step1 = (await wiz.locator('text=选择模板').count().catch(() => 0)) > 0;
      ui.wizard.cards = await wiz.locator('button:has-text("智能客服")').count().catch(() => 0);
      await wiz.locator('button:has-text("智能客服")').first().click({ timeout: 8000 });
      await page.waitForTimeout(1200);
      ui.wizard.step2 = (await wiz.locator('text=命名与知识库').count().catch(() => 0)) > 0;
      await page.screenshot({ path: path.join(OUT, 'ragapp-wizard.png'), fullPage: true });
      await page.keyboard.press('Escape');
      await page.waitForTimeout(600);
    } catch (e) { ui.error = String(e.message).slice(0, 200); }

    // 清理：删掉界面测试创建的触发器，并复查确实清干净（断言，不留脏数据）
    ui.leftoverAfterCleanup = -1;
    try {
      if (token) {
        const l = await (await apiCall('GET', '/ragorches/triggers?page=1&pageSize=100')).json();
        for (const t of (((l.data || {}).list) || [])) {
          if (String(t.name).indexOf('E2E界面触发器') === 0) await apiCall('DELETE', '/ragorches/triggers/' + t.id);
        }
        const l2 = await (await apiCall('GET', '/ragorches/triggers?page=1&pageSize=100')).json();
        ui.leftoverAfterCleanup = ((((l2.data || {}).list) || []).filter(x => String(x.name).indexOf('E2E界面触发器') === 0)).length;
      } else {
        ui.cleanupError = 'no token (login for cleanup failed)';
      }
    } catch (e) { ui.cleanupError = String(e.message).slice(0, 120); }
    ui.apiCalls = [...seen];
    console.log('  ui :: ' + JSON.stringify(ui));
  }
  for (const x of results) console.log('  ' + x.route + ' :: len=' + x.textLen + ' bad=' + x.bad + ' api=' + ((x.api || []).length) + (x.error ? (' ERR=' + x.error) : ''));
  for (const x of mobileResults) console.log('  ' + x.route + ' (mobile) :: len=' + x.textLen + ' bad=' + x.bad + ' overflow=' + x.overflow + (x.error ? (' ERR=' + x.error) : ''));
  if (chat) console.log('  chat :: ' + JSON.stringify(chat));
  console.log('consoleErrors=' + consoleErrors.length + ' failedReqs=' + failedReqs.length);
  for (const e of consoleErrors.slice(0, 8)) console.log('  CE: ' + e);

  const bad = results.filter(x => x.error || x.bad);
  const mobBad = mobileResults.filter(x => x.error || x.bad);
  const uiFail = !!ui && (ui.error ? true : (ui.triggers.open !== true || ui.triggers.newButton !== true || ui.triggers.createdRow !== true || ui.triggers.fireOk !== true || !(ui.triggers.logs > 0) || ui.archive.tab !== true || ui.archive.runOk !== true || ui.wizard.open !== true || ui.wizard.step1 !== true || !(ui.wizard.cards > 0) || ui.wizard.step2 !== true || ui.leftoverAfterCleanup !== 0));
  fs.writeFileSync(path.join(OUT, 'report.json'), JSON.stringify({ afterLogin, loginAttempts, results, mobileResults, chat, ui, consoleErrors, failedReqs, apiCalls }, null, 2));
  await browser.close();
  console.log('== verify-pages: pages=' + results.length + ' bad=' + bad.length + ' mobile=' + mobileResults.length + ' mobBad=' + mobBad.length + ' consoleErrors=' + consoleErrors.length + ' uiFail=' + (uiFail ? 1 : 0) + ' ==');
  process.exit(bad.length || mobBad.length || consoleErrors.length || uiFail ? 1 : 0);
})().catch((e) => {
  console.log('FATAL ' + String((e && e.stack) || e));
  process.exit(1);
});