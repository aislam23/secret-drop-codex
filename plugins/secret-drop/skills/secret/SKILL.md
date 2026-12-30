---
name: secret
description: Use Secret Drop for login, password, token and API key entry or rotation in a project dotenv file or GitHub Actions secrets. Сохранить логин, пароль, токен или ключ без вставки значения в чат.
---

Use the plugin's request_secret tool when a user wants to save credentials or you need a new secret. Only ask for variable names and destinations in chat. Never put values or examples containing actual credentials in tool arguments, prompts, shell commands, files or logs. If the user pasted a live secret into chat, advise revocation and request a fresh value via the dialog.

1. Use the current project's absolute local directory. Default to .env in that directory. Accept a local .env.suffix basename only. For GitHub require the user's explicit choice and confirmed owner/repo. Use github for GitHub only, both for both destinations. Never infer consent to transmit credentials.
2. Tell the user to check the destination and type only in the separate Secret Drop window. Group all requested names that share one directory, file, target and repository. For two or more names, call request_secret ONCE with names, for example names=["DB_LOGIN","DB_PASSWORD","API_KEY"]. Never split a group into single calls. For one name use name. Omit the unused property. For more than 32 names use groups of up to 32. Make separate calls only for distinct destinations or overflow, sequentially. Stop on cancellation or error. A skip applies to the single name. Do not retry uploads automatically.
3. Report only the returned status and variable name. Use environment variable references afterwards. Never inspect dotenv contents, print environment values, take screenshots of the dialog, or use UI automation to enter or recover secrets. If unavailable, stop and explain how to enable the plugin.
