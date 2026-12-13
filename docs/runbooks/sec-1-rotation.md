# Runbook: SEC-1 secret rotation and cleanup (v1 server)

Run this by hand on the v1 server. Keep the new secret values out of agent sessions, chat, and commits.
Do the steps in order: deploy the logging fix **before** rotating, so the new values never reach the journal.

## What was exposed

| Secret | Where it leaked | Live value exposed? |
|---|---|---|
| `GOLF_COURSE_API_KEY` | Committed in `QUICK_START_DEPLOYMENT.md` (commits `5aea128` and `463d315`, 2026-01-10) in a **public** repo, and in the server's `.env.*.bkp` files | **Yes**: same as prod |
| `DB_PASSWORD` (`mayham_prod_user`) | The systemd journal (`log.Print(dsn)` and `DB_PASSWORD is set to …` on every startup) | **Yes** |
| `JWT_SECRET` | `.env.*.bkp` files. Old values in git history (`mayhamapi/.env`) don't match prod. | Rotate anyway |
| `SMTP_PASSWORD` (app password) | `.env.*.bkp` files | Rotate anyway |
| `BACKUP_DB_PASSWORD` (`mayham_backup_user`) | `.env.*.bkp` files | Rotate anyway |

## 1. Deploy the logging fix

Merge the SEC-1 "stop logging database credentials" change, then deploy it:

```bash
cd /root/may-ham-scoreboard/mayhamapi && ./scripts/deploy.sh
```

Check the fix: after the restart, `sudo journalctl -u golf-api -n 50 | grep -Ei 'password=|is set to'` returns nothing.

## 2. Rotate

Edit `mayhamapi/.env.production` (the source of truth that `deploy.sh` copies to `/opt/golf-tournament/backend/.env.production` with mode 600). Generate random values with `openssl rand -base64 36 | tr -d '/+='`.

1. **DB app user:**
   ```bash
   sudo -u postgres psql -c "\password mayham_prod_user"   # prompts, so it stays out of shell history
   ```
   Set `DB_PASSWORD` to the new value.
2. **DB backup user:** `sudo -u postgres psql -c "\password mayham_backup_user"`, then update `BACKUP_DB_PASSWORD`. If backups also use `~/.pgpass` or a cron environment, update those too.
3. **`JWT_SECRET`:** `openssl rand -base64 48`. Everyone gets logged out; that's fine off-season.
4. **SMTP:** in the Google account that sends mail, go to Security → App passwords. Create a new app password, set `SMTP_PASSWORD`, then **revoke the old one**.
5. **`GOLF_COURSE_API_KEY`:** in the golfcourseapi.com dashboard, generate a new key, set it, then **revoke the old one**.
6. If `.env.development` shares any of these values with prod, give it different throwaway values.

## 3. Apply and verify

```bash
sudo cp mayhamapi/.env.production /opt/golf-tournament/backend/.env.production
sudo chown golftournament:golftournament /opt/golf-tournament/backend/.env.production
sudo chmod 600 /opt/golf-tournament/backend/.env.production
sudo systemctl restart golf-api
cd mayhamapi && ./scripts/verify-deployment.sh production
```

Then in the app: log in, request a password-reset email, and search for a golf course.
Run one backup by hand (`./scripts/backup-database.sh`) to confirm the backup user still works.

## 4. Delete stray files

```bash
shred -u /root/may-ham-scoreboard/mayhamapi/.env.*.bkp
sudo find / -xdev -name '.env*.bkp' 2>/dev/null      # should print nothing
```

## 5. Purge the journal

journald can't delete lines for a single service, so this clears **all** journal history on the host (decided for SEC-1):

```bash
sudo journalctl --rotate
sudo journalctl --vacuum-time=1s
sudo grep -rlE 'password=|is set to' /var/log/golf-tournament 2>/dev/null   # remove any files listed
```

## 6. Make the gitleaks history scan pass

The old key is still in git history. History isn't rewritten: the repo goes to maintenance and then archive (HYG-1), and a revoked key is worthless.
**Only after step 2.5 is done**, add these fingerprints to a separate `.gitleaksignore` file at the repo root (not `.gitleaks.toml`: they aren't TOML) and commit:

```
# GOLF_COURSE_API_KEY committed 2026-01-10; revoked and rotated <date> (SEC-1)
463d315109f0ff88ce988b854f4b2e953b9f4f83:QUICK_START_DEPLOYMENT.md:generic-api-key:56
463d315109f0ff88ce988b854f4b2e953b9f4f83:QUICK_START_DEPLOYMENT.md:generic-api-key:73
5aea1286e98fdc5407421eb6dc7fbb5a63fbb805:QUICK_START_DEPLOYMENT.md:generic-api-key:56
5aea1286e98fdc5407421eb6dc7fbb5a63fbb805:QUICK_START_DEPLOYMENT.md:generic-api-key:73
```

Check: `gitleaks git --redact --config .gitleaks.toml .` exits 0. This needs gitleaks **8.25 or later**: the Ubuntu apt package (8.16) has no `git` subcommand and doesn't understand `[[allowlists]]`. Install the release binary that CI pins (8.30.1) into `/usr/local/bin`.

## 7. GitHub settings

Repo → Settings → Advanced Security (Code security): turn on **Secret scanning** and **Push protection**.
Look at Security → Secret scanning alerts and close any for the old key as **Revoked**.
Enable the local hook in each clone: `git config core.hooksPath .githooks`.
