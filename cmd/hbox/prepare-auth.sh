#!/usr/bin/env bash

# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Modified for hbox: use jq instead of Node.js in the lean image.
# Source this with HOME set to the sandbox's Codex home parent.
: "${CODEX_AUTH_ACCESS_TOKEN:?missing required env: CODEX_AUTH_ACCESS_TOKEN}"
: "${CODEX_ACCOUNT_ID:?missing required env: CODEX_ACCOUNT_ID}"
[[ "$CODEX_ACCOUNT_ID" != openshell:resolve:* ]] || {
    echo "CODEX_ACCOUNT_ID must be a literal identifier" >&2
    exit 1
}

mkdir -p "$HOME/.codex"
(umask 077; jq -n '
  def b64u: tojson | @base64 | gsub("[+]"; "-") | gsub("/"; "_") | sub("=+$"; "");
  def fallback_id($now):
    [
      ({alg: "none", typ: "JWT"} | b64u),
      ({iss: "https://auth.openai.com", aud: "codex", sub: "openshell-agent",
        email: "agent@openshell.local", iat: $now, exp: ($now + 3600)} | b64u),
      "placeholder"
    ] | join(".");

  # Preserve endpoint-bound provider placeholders verbatim.
  now as $now | {
    auth_mode: "chatgpt",
    OPENAI_API_KEY: null,
    tokens: {
      id_token: (env.CODEX_AUTH_ID_TOKEN | select(length > 0) // fallback_id($now | floor)),
      access_token: env.CODEX_AUTH_ACCESS_TOKEN,
      refresh_token: (env.CODEX_AUTH_REFRESH_TOKEN | select(length > 0) // "gateway-managed-refresh-token"),
      account_id: env.CODEX_ACCOUNT_ID
    },
    last_refresh: ($now | todateiso8601)
  }
' > "$HOME/.codex/auth.json")
chmod 600 "$HOME/.codex/auth.json"
