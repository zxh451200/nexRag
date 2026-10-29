#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""verify-dex-oidc.py —— 用**真实 OIDC 实现**（Dex）验证第三方快捷登录链路。

为什么要这个脚本：仓库里的 contract-sso.ps1 用的是本机自建的最小 OIDC 提供方 testidp，
能证明「框架真的去 discovery / 换码 / 验签」，但那毕竟是自己写的一方。本脚本对接
Dex（CNCF 项目，真实 IdP 实现，RS256 + JWKS + PKCE 校验），把同一链路在真实实现上跑一遍。

前置（脚本不负责启动这些）：
  1. Dex v2.46.1 已在本机运行，issuer=http://127.0.0.1:5556/dex，配置要点：
       storage: {type: memory}；enablePasswordDB: true
       staticClients: [{id: nexrag-dex, secret: nexrag-dex-secret,
                        redirectURIs: [http://127.0.0.1:18080/login/oauth/oidc]}]
       staticPasswords: [{email: dex@example.com, username: dexuser, userID: dex-user-1,
                          hash: <bcrypt of Dex@12345>}]
  2. nexadmin-server 已按 auth.providers.oidc = {issuer: http://127.0.0.1:5556/dex,
       client_id: nexrag-dex, client_secret: nexrag-dex-secret} 启动（config/config.yaml 用户区）。
  3. 本机 MySQL、超管 admin/Admin@12345 可登录；python3 + requests。

用法：python3 verify-dex-oidc.py [--api http://127.0.0.1:18080/api/v1]

输出 JSON：start/authHost/loginPost/callback/needBind/bind/accessToken/me。
成功判据：callback=200 且 needBind=true，bind=200 且 accessToken=true，me=[200, "admin"]。
"""
import argparse
import html as htmllib
import json
import re
import sys
from urllib.parse import urljoin, urlparse, parse_qs

import requests


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--api", default="http://127.0.0.1:18080/api/v1")
    ap.add_argument("--redirect", default="http://127.0.0.1:18080/login/oauth/oidc")
    ap.add_argument("--dex-user", default="dex@example.com")
    ap.add_argument("--dex-pass", default="Dex@12345")
    ap.add_argument("--bind-user", default="admin")
    ap.add_argument("--bind-pass", default="Admin@12345")
    a = ap.parse_args()
    out = {"hops": []}
    s = requests.Session()

    start = s.get(a.api + "/auth/oauth/oidc/start", params={"redirect": a.redirect}, timeout=20)
    auth = (start.json().get("data") or {}).get("authUrl") or ""
    out["start"] = start.status_code
    out["authHost"] = urlparse(auth).netloc
    if not auth:
        print(json.dumps({"error": "start 未返回 authUrl"}))
        return 1

    # 跟随到登录表单
    cur, html = auth, ""
    for _ in range(8):
        r = s.get(cur, allow_redirects=False, timeout=20)
        if r.status_code in (301, 302, 303, 307, 308):
            cur = urljoin(cur, r.headers["Location"])
            continue
        html = r.text
        break
    m = re.search(r'<form[^>]+action="([^"]+)"', html)
    if not m:
        print(json.dumps({"error": "未找到登录表单", "snippet": html[:200]}))
        return 1
    action = urljoin(cur, htmllib.unescape(m.group(1)))
    r = s.post(action, data={"login": a.dex_user, "password": a.dex_pass}, allow_redirects=False, timeout=40)
    out["loginPost"] = r.status_code

    code = state = ""
    for _ in range(12):
        loc = r.headers.get("Location", "")
        if loc:
            cur = urljoin(cur, loc)
        if cur.startswith(a.redirect):
            q = parse_qs(urlparse(cur).query)
            code = (q.get("code") or [""])[0]
            state = (q.get("state") or [""])[0]
            break
        r = s.get(cur, allow_redirects=False, timeout=20)
        out["hops"].append([r.status_code, urlparse(cur).path])
        if r.status_code in (301, 302, 303, 307, 308):
            continue
        # Dex 的审批页：POST 隐藏字段 req + approval=approve
        hidden = dict(re.findall(r'<input type="hidden" name="([^"]+)" value="([^"]*)"', r.text))
        if "req" in hidden and hidden.get("approval") is not None:
            r = s.post(cur, data={"req": hidden["req"], "approval": "approve"}, allow_redirects=False, timeout=30)
            out["hops"].append(["approve", r.status_code])
            continue
        break
    out["gotCode"] = bool(code)

    if not code:
        print(json.dumps(out, ensure_ascii=False))
        return 1

    cb = s.post(a.api + "/auth/oauth/oidc/callback", json={"code": code, "state": state}, timeout=30)
    d = (cb.json().get("data") or {})
    out["callback"] = cb.status_code
    out["needBind"] = bool(d.get("needBind"))
    token = d.get("accessToken") or ""
    if d.get("bindToken"):
        b = s.post(a.api + "/auth/oauth/bind",
                   json={"bindToken": d["bindToken"], "username": a.bind_user, "password": a.bind_pass}, timeout=30)
        bd = (b.json().get("data") or {})
        out["bind"] = b.status_code
        token = bd.get("accessToken") or ""
    else:
        # 该第三方身份已绑定过：callback 直接签发会话，不再需要 bind
        out["alreadyBound"] = True
    out["accessToken"] = bool(token)
    if token:
        me = s.get(a.api + "/auth/me", headers={"Authorization": "Bearer " + token}, timeout=20)
        out["me"] = [me.status_code, (me.json().get("data") or {}).get("username")]
    print(json.dumps(out, ensure_ascii=False))
    ok = (out.get("callback") == 200 and out.get("accessToken") and out.get("me") == [200, a.bind_user]
          and (out.get("bind") == 200 if out.get("needBind") else True))
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
