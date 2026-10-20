// verify-pages.mjs —— 前端逐页可视化联调（真实后端 + 真实 MySQL）。
// 由 verify-pages.ps1 编排调用；也可单独用：
//   RAGV_BASE=http://127.0.0.1:5173 RAGV_OUT=D:\...\data\rag-verify \
//   RAGV_CHROME="C:\Program Files\Google\Chrome\Application\chrome.exe" node verify-pages.mjs
// 依赖：playwright-core（仓库外安装即可），本机 Chrome/Edge。
import { chromium } from 'playwright-core';
import fs from 'node:fs';
import path from 'node:path';

const BASE = process.env.RAGV_BASE || 'http://127.0.0.1:5173';
const OUT = process.env.RAGV_OUT || 'data/rag-verify';
const CHROME = process.env.RAGV_CHROME || 'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe';
const ROUTES = (process.env.RAGV_ROUTES || 'ragkb,ragdoc,ragchat,ragmodel,ragagent,ragorch,ragapp,ragapi,ragchannel,ragops,ragvoice').split(',').filter(Boolean);
const RAGV_USER = process.env.RAGV_USER || 'admin';
const RAGV_PASS = process.env.RAGV_PASS || 'Admin@12345';

const launchOpts = { headless: true };
if (fs.existsSync(CHROME)) launchOpts.executablePath = CHROME;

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

async function login(page) {
  await page.goto(BASE + '/', { waitUntil: 'domcontentloaded', timeout: 60000 });
  await page.waitForSelector('input[name="username"]', { timeout: 30000 });
  await page.fill('input[name="username"]', RAGV_USER);
  await page.fill('input[name="password"]', RAGV_PASS);
  await page.click('button[type="submit"]');
  await page.waitForFunction(() => !document.querySelector('input[name="password"]'), null, { timeout: 30000 }).catch(() => {});
  await page.waitForTimeout(2500);
  await dismissPopups(page);
  return page.url();
}

(async () => {
  fs.mkdirSync(OUT, { recursive: true });
  const browser = await chromium.launch(launchOpts);
  const page = await (await browser.newContext({ viewport: { width: 1440, height: 900 } })).newPage();
  const consoleErrors = []; const failedReqs = []; const apiCalls = [];
  page.on('console', m => { if (m.type() === 'error') consoleErrors.push(m.text().slice(0, 300)); });
  page.on('requestfailed', r => failedReqs.push(r.url().replace(BASE, '') + ' :: ' + (r.failure() && r.failure().errorText)));
  page.on('response', r => { const u = r.url(); if (u.indexOf('/api/v1/') >= 0) apiCalls.push(r.status() + ' ' + u.replace(BASE, '')); });

  const afterLogin = await login(page);
  console.log('URL after login: ' + afterLogin);

  const results = [];
  for (const r of ROUTES) {
    const before = apiCalls.length;
    try {
      await page.goto(BASE + '/' + r, { waitUntil: 'domcontentloaded', timeout: 45000 });
      await page.waitForTimeout(2500);
      await dismissPopups(page);
      await page.waitForTimeout(800);
      const text = (await page.innerText('body')) || '';
      await page.screenshot({ path: path.join(OUT, r + '.png'), fullPage: true });
      const bad = /Internal Server Error|Unexpected Application Error|页面出错|Something went wrong/i.test(text);
      results.push({ route: r, textLen: text.length, bad, api: apiCalls.slice(before) });
    } catch (e) { results.push({ route: r, error: String(e.message).slice(0, 200) }); }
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

  for (const x of results) console.log('  ' + x.route + ' :: len=' + x.textLen + ' bad=' + x.bad + ' api=' + ((x.api || []).length) + (x.error ? (' ERR=' + x.error) : ''));
  if (chat) console.log('  chat :: ' + JSON.stringify(chat));
  console.log('consoleErrors=' + consoleErrors.length + ' failedReqs=' + failedReqs.length);
  for (const e of consoleErrors.slice(0, 8)) console.log('  CE: ' + e);

  const bad = results.filter(x => x.error || x.bad);
  fs.writeFileSync(path.join(OUT, 'report.json'), JSON.stringify({ afterLogin, results, chat, consoleErrors, failedReqs, apiCalls }, null, 2));
  await browser.close();
  console.log('== verify-pages: pages=' + results.length + ' bad=' + bad.length + ' consoleErrors=' + consoleErrors.length + ' ==');
  process.exit(bad.length || consoleErrors.length ? 1 : 0);
})();