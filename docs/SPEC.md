# Online TV Menu — Project Specification

| | |
|---|---|
| **Status** | Design complete except the open point in §17 (O12). Implementation planned in `IMPLEMENTATION_PLAN.md`; code only for tasks the user has approved. |
| **Date** | 2026-12-09 |
| **Working guide** | `CLAUDE.md` (auto-loaded): rules, layout and a map of this file. Until 2026-12-04 it was a condensed copy of this spec; this file is now the **only full record**. |
| **This file** | The complete specification for the implementation stage. It stands in for the design discussion itself, which is no longer available. |

**Reading conventions**
- Everything here is **agreed** unless it is marked:
  - **(derived)**: not discussed explicitly, but follows from the agreed rules. Implement it as written unless the user decides otherwise.
  - **(impl.)**: deliberately left to the implementation stage (§16).
  - **→ O*n***: an open point with a recommendation (§17). Not decided.
- **Change rule:** a later decision overrides an earlier one, but every conflict is pointed out to the user before it is recorded. Decisions are recorded here; `CLAUDE.md` changes only when its rules, layout or section map change.
- "Manager" means the **Menu manager** role. **M/A** in tables means "managers and admins".
- Names in examples (`tv.example.com`, "Burgers board", "Downtown #12", code `ABCD-EFGH`) are illustrations only.

## Contents
1. Overview
2. Glossary
3. Architecture & deployment
4. Users, roles & GUI security
5. Domain model
6. Lifecycle rules: archive, delete, move, assign
7. Images: slots, placeholders, serving
8. History log
9. TV authentication & registration
10. TV ↔ server protocol
11. TV app
12. Web admin GUI
13. Operations & maintenance
14. Technology choices
15. Decision log: superseded and rejected alternatives
16. Deferred to implementation
17. Open points

---

## 1. Overview

### 1.1 What the system does
Digital menu boards. Stores show their menus on Android TVs. Each menu is a **single static picture**
shown full-screen. Managers upload the pictures in a web GUI, keep them in **image-slots**, and assign
a slot to each TV. Changes are pushed to the TVs when they **go live**: at once, or at the time set by
an **update plan** (§6.8). App updates reach the TVs the same way.

### 1.2 Parts
| Part | Responsibility | Technology |
|---|---|---|
| **Android TV app** | Registers with the server by certificate; downloads and caches its menu image, prepares it once (rotated, scaled and encoded on the TV) and shows it full-screen through the hardware video layer where that is sharper, otherwise in a normal view (§11.7); shows a placeholder or text when it has no menu; stays online in a foreground service; installs app updates. | Kotlin, Android 11+ |
| **Server** | Admin API for the GUI; TV API (mutual TLS); PostgreSQL; image, thumbnail and APK files on disk; signs TV certificates; pushes events over SSE; keeps the history log. | Go |
| **Web admin GUI** | Manages franchises, stores, TVs, image-slots, placeholders, pending registrations and app updates; shows the history and a dashboard. | React, served by Caddy |

### 1.3 Expected scale
Under two dozen stores with about a dozen TVs each (≈ 300 TVs) for the next 5 years. One Go server and
one PostgreSQL instance are ample; no clustering is planned (derived).

**TV hardware**: Chinese off-brand Android TVs; two models are available for testing (the sample since
2026-12-04, a second model since 2026-12-05).

**Operating hours** (2026-12-08): the stores **switch their TVs off at night**. Whatever goes live
overnight reaches them when they are switched on in the morning (§6.8, §11.12).

**Starting point** (agreed 2026-12-04): the system starts empty; there is no data to import. The product
name is **"Online TV Menu"** (GUI app name and the TV app's label; renamed from "Online Menu" on 2026-12-08,
with the repository and the host folders); the TV app gets a simple placeholder icon.

### 1.4 Principles
- **The server is the source of truth.** The TV caches what it needs to keep working offline and
  re-checks its state on every connection.
- **Push, then pull.** SSE events are notifications only; the TV then asks for its state and downloads
  what changed. No safety-net polling.
- **Unstable networks are normal (hard requirement, agreed 2026-12-05).** Store networks drop out:
  there is a scheduled nightly network reboot (about 04:00 now; the time may shift), besides ordinary
  outages. The design must hold up regardless: every TV and the server reconnect by themselves when
  the network returns, nothing is lost or left half-done by a dropped connection, and a TV keeps
  showing its last good picture meanwhile. No feature may depend on the network being up at a
  particular time; users are only asked, verbally, to avoid scheduling releases around the maintenance
  time.
- **Images are served as uploaded.** The TV rotates and scales them. The server's only image processing
  is making thumbnails.
- **Machines use certificates, people use Microsoft accounts.** TVs authenticate with client
  certificates from a private CA; GUI users sign in with Microsoft Entra ID.
- **Two-stage deletion.** Archive first, then delete. Archived entities are frozen. (Exceptions, deleted
  directly: update plans, which are settings, not content, §5.11; and expired TVs, which can't be
  archived, §6.4.)
- **Nothing is forgotten.** The history log uses snapshot references and, like old image versions and
  thumbnails, is kept forever.
- **Neutral texts on TVs.** Customers see "No menu assigned", never internal terms like "slot".
- **Multilingual.** English, Russian and Kyrgyz; more languages through translation files.

---

## 2. Glossary

| Term | Meaning |
|---|---|
| **Franchise** | Top-level group. Owns stores, image-slots and up to two placeholder sets. |
| **Store** | A location. Belongs to exactly one franchise; holds TVs. |
| **TV** | A physical Android TV running the app, and its record on the server. Belongs to exactly one store (the only exception: revoked records whose store was deleted, §6.4). Its franchise is the store's franchise. |
| **Image-slot** ("slot") | A named menu board shared by all stores of a franchise. Has a fixed orientation and holds one image per size. Assigned to TVs. |
| **Size** | 1080p, 768p or 720p, with exact pixel dimensions per orientation (§7.1). |
| **Size class** | The size a TV should get, worked out from the resolution it displays at (§7.5). |
| **Prepared picture** | A menu image or placeholder drawn for the TV's rotation and display size and encoded on the TV as a one-frame video, shown through the hardware video layer at the panel's resolution; made once and persisted (§11.7). Only on TVs whose interface runs below the display size. |
| **Orientation** | Of a slot or placeholder set: landscape or portrait. Never changes. |
| **Rotation** | Of a TV: 0°, 90°, 180° or 270°, i.e. how the panel is mounted. Set by a manager or admin: the TV can't detect it, so the server tells it. 0°/180° → landscape, 90°/270° → portrait. **90° = the image is rotated 90° clockwise** (its top faces right). |
| **Placeholder set** | Optional per-franchise, per-orientation set of images shown when a TV has no menu to show (§7.4). |
| **Version register** | Per slot and per placeholder set: the list of whole-set versions, used for rollback. Separate from the history log. |
| **Version** | One whole-set snapshot: which file is used for each size. |
| **Update plan** | A named schedule that decides **when** changes go live (§5.11, §6.8). **Menu update plans** govern image changes of slots and placeholder sets; **app update plans** govern when TVs get a new app version. |
| **Schedule** | Of an update plan: **at once**, **one-off** (one date and time) or **recurring** (weekdays and times of day). |
| **Default plans** | The **default menu plan**, which every franchise starts on, and the **default app plan**, which every TV starts on. Editable; never deleted; at once or recurring only. |
| **Live / pending** | Live: what TVs are served now. Pending: a change made under a plan that hasn't gone live yet. |
| **Release** (of a plan) | A pending change going live, at its plan's next time, or at once with **Release now**; on an app plan, a new app version made available to its TVs (§11.12). |
| **Software release** | A merge into the repository's `release` branch, with its date-based version, e.g. `2026.12.8-1` (§14.1). Not a plan's release (agreed 2026-12-09). |
| **App version** | An uploaded APK (§5.10). Released to TVs by their app plan; never "a release" by itself. |
| **History log** | The unified record of changes to all entities (§8). |
| **Snapshot reference** | An id plus the name at the time, stored in a history entry so the entry survives deletion. |
| **Cascade** | An effect on other entities caused by one action. Logged as one entry per affected entity, linked by `caused_by_entry_id`. |
| **Active / archived** | Normal state / deactivated state of franchises, stores, slots and TVs. |
| **Frozen** | Read-only. Archived entities offer only Un-archive and (Admins) Delete; the exceptions for archived TVs are in §6.2. |
| **Revoked** | Final TV state after its certificate was revoked. The record is kept until the latest certificate issued to it has expired, then deleted automatically. |
| **Expired** | Final TV state after its certificate's expiry date passed. Can only be deleted. |
| **Pending request** | Registration request from a device the server doesn't know. Waits for a manager or admin to register or dismiss it. |
| **Re-key request** | Registration request whose Android ID belongs to an active or archived TV. Approved with **Replace certificate** (§9.7). |
| **Dismissed device** | An Android ID whose registration requests are refused until an Admin un-dismisses it. |
| **Code** | Short code shown on the TV while it registers: the first **8 characters** of its public-key fingerprint in **Base32** (A–Z, 2–7, upper case), shown in two groups, e.g. `ABCD-EFGH`. The GUI shows the same code, so people can match a request to a physical TV. The **cert code** identifies a TV's certificate the same way (from the certificate's key). |
| **Android ID** | `Settings.Secure.ANDROID_ID`. Survives app reinstalls and data clears; changes only on a factory reset; depends on the APK signing key. |
| **Display info** | Rotation, TV language, display path setting, launcher mode, TV name, store name, franchise name. Sent by the server; persisted on the TV. |
| **Launcher mode** | Per-TV setting (Admins): the app offers itself as the TV's home app, so the firmware doesn't stop it in standby and the menu returns after a wake (§11.3). |
| **Staff screen** | The TV app's small screen behind a long press of OK: what waits for a person at the TV (an update's confirmation, choosing the app as home app), a read-only status and the TV's own settings (§11.7). |
| **Assignment state** | Persisted on the TV: assigned / none / slot archived. |
| **Diagnostic overlay** | Small text box in the bottom-right corner, over a placeholder: franchise, store, TV name, status text. |
| **Text fallback** | Full-screen text with the same information, used when there is no placeholder for the TV's orientation. |
| **Menu visible / hidden / screen off** | Whether the app's screen is on the TV's screen, or the TV's screen is off (standby). Reported by the TV (§11.11). |
| **Online / offline** | A TV is online while its SSE connection is open. It counts as offline after 5 minutes without one. |
| **Connection gap** | The time between two of a TV's connections. Once the TV is back, the server works out its cause (powered off, app restarted, standby, disconnected while on) and how long the screen was on during it (§10.7). |
| **Needs attention** | The Dashboard's list of problems (§12.3). |
| **Server time** | The server's current time, carried in every server response. |
| **Last known server time** | The TV's persisted, forward-only copy of the latest server time it received. Starts at the APK's build date. |
| **Root CA, server intermediate, TV intermediate** | The private PKI between TVs and the server (§9.1). |
| **Certificate journal** | Append-only file of issued, replaced and revoked TV certificates, replayed over the database at start-up (§3.9). |
| **System user** | The fixed user recorded for automatic actions. |
| **Menu manager, Admin** | The two GUI roles (§4). |

---

## 3. Architecture & deployment

### 3.1 Technology
| Part | Choice |
|---|---|
| Android TV app | Kotlin, **Android 11+** |
| Server | Go |
| Web admin GUI | React, built into static files |
| Database | PostgreSQL |
| Image, thumbnail and APK files | Server filesystem (bind mount) |
| GUI web server and TLS | Caddy |
| Deployment | Docker Compose, **on-premise or on a Linux VPS** |

Libraries, tools, repository, CI and testing: §14.

### 3.2 Containers
| Container | Runs | Published port |
|---|---|---|
| `server` | Go server with two listeners: admin API (internal) and TV listener (public, or only on the company VPN: chosen at deployment, §3.3) | **8443** (TV listener) |
| `frontend` | Caddy: serves the built React app, proxies `/api/...` to the admin listener, obtains the Let's Encrypt certificate | **443** |
| `db` | PostgreSQL | none |

- All containers have **Docker health checks** and an **automatic restart policy**.
- Server logs go to **standard output** and are collected by Docker, with **log rotation** set in
  Docker Compose for all containers (e.g. 10 files × 50 MB): Docker's default keeps logs forever and
  would eventually fill the disk. (Technical logs only; the history log stays in the database forever.)

### 3.3 Network
```
Admin browser ── HTTPS :443 (Let's Encrypt, HSTS) ──► frontend (Caddy)
                                                         │ /api/...  (internal Docker network)
                                                         ▼
                                              server: admin API listener (not published)
                                                         │
                                                         ▼
                                                        db (internal only)

Android TV ── TLS :8443, tv.example.com (private CA, client certificates) ──► server: TV listener
```
- Docker publishes only **443** (frontend) and **8443** (TV listener; only on the VPN interface if the
  TVs use the VPN, §13.5). The host's own SSH port is open for deployment (§14.6). The database is
  internal only.
- **Two hostnames**: one for the GUI, a separate one for the TVs (e.g. `tv.example.com`) on a separate
  port (e.g. **8443**).
- The TV **hostname and port are built into the APK**: one build per deployment, always a hostname,
  never an IP address.
- Store networks must allow **outbound** traffic to the TV port.
- The store networks are the **operator's own** (2026-12-06): the TV port is allowed there and nothing
  inspects TLS. Only the upstream provider might block the port.
- **The route is a deployment choice, not a design one** (agreed 2026-12-08, closing O15): the TVs
  reach the TV port over the internet, or through the company's **WireGuard VPN** with the TV listener
  only on the server's VPN interface. The APK holds a hostname, the server certificate is issued for
  it, and the GUI is unaffected; only DNS (which address the TV hostname resolves to) and the host's
  network set-up differ (§13.5). Recommended: the VPN (the endpoints that need no certificate are then
  reachable only from the company's own sites, and the provider can't block the port).
- The GUI and its API share one origin (Caddy proxies `/api/...`), so there is **no CORS**.

### 3.4 GUI TLS
- Let's Encrypt certificate, obtained and renewed automatically by Caddy through the **TLS-ALPN
  challenge on port 443**. **No port 80.**
- All GUI access is HTTPS only. The GUI sends an **HSTS** header, so browsers always use HTTPS after
  the first visit.

### 3.5 Server listeners
- **Admin API listener**: on the internal Docker network only, not published; reached through Caddy's
  proxy.
- **TV listener**: published on its port, to the internet or only on the VPN interface (§3.3). The Go
  server **terminates TLS itself** and verifies client certificates and
  their records (§9.2). There is no reverse proxy in this path.
- Admin routes don't exist on the TV listener, and TV routes don't exist on the admin listener.

### 3.6 Storage (bind mounts)
| Host path | Contents |
|---|---|
| `/srv/online-tv-menu/images` | Slot and placeholder image files; **thumbnails** and **uploaded APKs** in their own subfolders. Covered by the same backup. |
| `/srv/online-tv-menu/pgdata` | PostgreSQL data |
| `/srv/online-tv-menu/secrets` | TV intermediate CA key and certificate; server TLS certificate, chain and key; the key that encrypts stored refresh tokens; the certificate journal; the configuration file (§14.2). **Readable only by the server** (owned by its non-root user, mode 700; writable, for the journal). Certificate files are named by their place in the hierarchy (below). |

**Certificate files in the secrets folder** (agreed 2026-12-09). PEM; each `.crt` holds its **full
chain** up to the root, in order, and its key sits next to it in the `.key` of the same name. The
CA tool writes them that way (§14.2); the server checks each chain when it loads it (order, signatures,
roles, exactly three certificates for the TV listener, the key matching) and refuses to start on a
wrong file.

| File | Contents |
|---|---|
| `root.server-ca.tv-listener.crt` / `.key` | The TV listener's TLS certificate → server intermediate → root. Renewed in place (§9.1) |
| `root.tv-ca.<YYYY-MM-DD>.crt` / `.key` | A TV intermediate → root, named by its issue date ("not before", checked at load). Two during a replacement (§9.1) |
| `/srv/online-tv-menu/caddy` | Caddy's data: Let's Encrypt certificates and account. Kept so that recreating the container doesn't request new certificates (Let's Encrypt rate limits). Not backed up: it can be obtained again. |

- The **root CA key** and the **server intermediate key** are never on the server. They are kept offline.
- Image files are **never changed in place** (derived): every upload is a new file, versions reference
  files, and whole-set versions share files.
- The server computes each image file's **SHA-256 hash** once at upload and stores it with the file. The
  TV protocol identifies images by this hash (§10.4).
- Image files are named by UUID, with the hash stored in the database (§14.2). Folder layout inside the
  mounts: (impl.).

### 3.7 Server configuration (derived)
The server needs at least:
- the GUI hostname (for Caddy), and the TV hostname and port (the same values are built into the APK);
- the Entra issuer address (`https://login.microsoftonline.com/<tenant ID>/v2.0`, which pins the
  tenant; in development the fake provider's), application (client) ID and client credential (kept in a
  secret file of its own, §14.2), the credential's **expiry date** (for the Dashboard warning, §12.3),
  and the app role names `MenuManager` and `Admin`;
- the GUI's origin (`https://<GUI hostname>`), which gives the sign-in's redirect address, and the key
  that encrypts refresh tokens (32 random bytes, a secret file of its own, §4.3);
- the app's **package name** and the **signing-certificate fingerprint** that uploaded APKs must have;
- the version it reports: from the environment, set by the deploy (§14.6), not from its build;
- the trusted TV intermediate(s): two during a replacement (§9.1);
- the paths of the images and secrets folders;
- the registration limits per network address: requests per minute and open pending streams (default
  20 each, §9.2), and the time endpoint's limit (default 60 per minute).

**Time zones** (agreed 2026-12-05): no time zone setting. All times are **stored in UTC** and converted
to a local time zone wherever needed. A time a viewer **enters** is in their local time zone and is
converted to UTC; it is **shown** to each viewer in theirs (§12.1); the server **executes** it at that
UTC moment, which its own clock may show in another zone. Example: "daily 06:00" entered at UTC+6 is
stored as 00:00 UTC and runs at 00:00 UTC, i.e. 09:00 on a server at UTC+9.

**Daylight saving time** (accepted, 2026-12-08): a recurring time stays at its UTC moment, so for a
viewer in a zone with daylight saving time it moves by an hour in local time when the clocks change.
Kyrgyzstan has none (UTC+6). Accepted risk (§13.4).

### 3.8 Backups and retention
- **Backup** = `pg_dump` + copies of the images and secrets folders, **weekly**, automated (§13.2). Backup tool and destination → O12.
- Backups contain the **TV intermediate key**, so they must be **encrypted and access-restricted**.
- The **offline keys** (root CA, server intermediate, app signing key) are backed up **separately and
  offline**, never together with the server backups.
- **Retention**: everything is kept forever: history log, thumbnails, old image versions (until the
  owning entity is deleted; thumbnails even beyond that) and uploaded APKs (derived). No limits.

### 3.9 Certificate journal
- The server **appends** every **issued, replaced and revoked** TV certificate (fingerprint, TV id,
  date) to an **append-only file** in the secrets folder.
- On start-up it **replays the journal** over the database: it re-revokes what was revoked and accepts
  renewals the database doesn't know (and, derived, re-applies certificate replacements).
- Purpose: restoring an **older database backup** can't resurrect revoked certificates or lock out TVs
  that renewed since.
- **Limit**: this only helps when the database is restored but the secrets folder survives. If both are
  restored from the same backup, the journal is as old as the database.
- TVs whose records are missing after a restore get the answer **"unknown"** and re-register (§9.13).

---

## 4. Users, roles & GUI security

### 4.1 Accounts and roles
- Sign-in with **Microsoft organizational accounts** (Microsoft Entra ID), **single tenant**: the
  user's own organization only. No local accounts or passwords.
- **Two roles**, each granted through its **own Entra group** (managed in Microsoft, not in the app):
  **Menu manager** and **Admin**.
- The two groups are mapped to Entra **app roles** `MenuManager` and `Admin`. The server reads the
  token's `roles` claim.
- A user in both groups gets Admin rights. A user in neither group sees the **Not authorized** page.
- The tenant has **Entra ID P1**, which group assignment to app roles requires (confirmed 2026-12-04).
- Both roles see **all franchises**, including archived entities.
- The user recorded in history entries (and so in "Created / Last changed") is the **Entra identity**: object
  ID plus display name at the time.

### 4.2 Permissions
| Action | Menu manager | Admin |
|---|---|---|
| View everything, including archived entities (managers: except App updates and app plans) | ✓ | ✓ |
| Franchises & stores: create, edit | ✓ | ✓ |
| Image-slots: create, edit | ✓ | ✓ |
| Images: upload, replace, remove (optional sizes), rollback | ✓ | ✓ |
| Placeholder: upload, replace, remove (sizes or whole set), rollback | ✓ | ✓ |
| Pending TVs: register (sign the certificate) | ✓ | ✓ |
| TVs: edit store, rotation, language, name, description | ✓ | ✓ |
| Assign / unassign a slot on a TV | ✓ | ✓ |
| Move a store (→ franchise), slot (→ franchise) or TV (→ store) | ✓ | ✓ |
| Menu update plans: create, edit, delete; set a franchise's or slot's menu plan; Release now / Discard pending | ✓ | ✓ |
| App update plans: create, edit, delete; set a TV's app plan | — | ✓ |
| Set a TV's display path setting (automatic / normal view, §11.7) | — | ✓ |
| Set a TV's launcher mode (on / off, §11.3) | — | ✓ |
| Archive / un-archive anything (franchises, stores, TVs, slots) | ✓ | ✓ |
| Pending TVs: dismiss (reject) | ✓ | ✓ |
| TVs: replace certificate (approve a re-key request) | ✓ | ✓ |
| App updates: upload APK | — | ✓ |
| Dismissed TVs: un-dismiss | — | ✓ |
| TVs: revoke certificate | — | ✓ |
| Delete anything (franchises, stores, TVs, slots). Exception: menu update plans, deleted by managers too (above) | — | ✓ |

- **Revoke** applies to active TVs. An archived TV is frozen; an Admin deleting it revokes it
  (derived from §6.2 and §6.4).

### 4.3 Sign-in and sessions
- **Flow**: the **Go server** runs the OpenID Connect authorization code flow with Entra.
- **Routes** (agreed 2026-12-11, M2 review). Sign-in is two page navigations through the server, both
  under `/api/` (all Caddy forwards): `GET /api/sign-in?returnTo=<page>` creates a **sign-in attempt**
  (random state, nonce and PKCE verifier; single use, 10 minutes) bound to the browser by a cookie, and
  redirects to Entra with `prompt=select_account` (the account picker every time, so a user who chose
  the wrong account can pick another); Entra returns to `GET /api/sign-in/callback` (the redirect
  address registered in Entra), which checks the cookie and state, deletes the attempt, exchanges the
  code, checks the ID token (issuer, audience, nonce, expiry), creates the session and redirects to the
  return page. The return page must be a path on our site (one `/`, then not `/` or `\`), otherwise
  the Dashboard: no open redirect. A failed callback redirects to `/login?signInError=<code>`
  (`signIn.cancelled`, `signIn.expired`, `signIn.failed`, `signIn.unavailable`); the details go to the
  log. `GET /api/session` answers the user (object ID, display name), role and CSRF token, or 401;
  **sign-out** is `DELETE /api/session`, which ends this app's session only, **not the Microsoft
  session** (staff use the same account for mail and Teams). A user with neither role still gets a
  session, for the Not authorized page; every other call answers it 403.
- Entra tokens (JWT ID and access tokens, refresh token) are **kept server-side**; of them **only the
  refresh token is stored** (the ID token is read once at sign-in and refresh; the access token is
  unused, since the server calls no Microsoft API). The browser only
  gets a **secure, HTTP-only session cookie** with **SameSite=Lax** (not Strict: the return from the
  Microsoft sign-in is a cross-site navigation, and with Strict the browser wouldn't send our cookies
  on it, so sign-in would fail or loop). State-changing calls are still protected by the CSRF token.
- **Session length: 7 days**, with **no inactivity sign-out**.
- **Sessions are stored in the database**, so a server restart signs no one out. Entra **refresh tokens
  are stored encrypted**, with the key in the secrets folder.
- **Role re-check on each token refresh** (about hourly): the role is updated if it changed; the
  session ends if the user is in neither group any more. If Microsoft **rejects** the refresh (account
  disabled or deleted, refresh token revoked), the session **ends at once**. If Microsoft simply
  **can't be reached** (outage, network problem), the session is kept and the refresh retried later.
  A rejection is an OAuth error answer from the token endpoint (`invalid_grant`, with an AADSTS code:
  50057 for a disabled account); no answer, or a 5xx / 429 answer, counts as can't be reached.
  The refresh is a **background job** (agreed 2026-12-11), every minute: it refreshes sessions that are
  due (1 hour after a success, 5 minutes after Microsoft couldn't be reached), so no request waits on
  Microsoft, one token is never refreshed twice at once, and idle sessions are checked too; it also
  deletes expired sessions and attempts. A refresh that finds no role ends the session, also one that
  started without a role (its user is signed out about an hour later and sees Not authorized again on
  the next sign-in; confirmed 2026-12-11). A stored token that can't be decrypted ends the session.
  Every request reads the role from the session, so a change applies from the next request.
- **Cookies**: `__Host-otm-session` and `__Host-otm-sign-in` (the attempt), random 256-bit values,
  Secure, HttpOnly, SameSite=Lax, Path=/; the database stores only their **SHA-256**, so a copy of it
  (a backup) gives no working session. Refresh tokens are encrypted with the session's id as associated
  data, so one can't be moved to another session.
- **Checked in P3** (2026-12-08, in the company tenant): sign-in with PKCE; the `roles` claim in the ID
  token from the two groups; a group change shows at the next refresh, within 1–2 minutes of the change;
  removing the user from both groups leaves no roles; a disabled account's refresh is rejected
  (`invalid_grant`, AADSTS50057); a user in neither group can still sign in (no roles → Not authorized
  page), because the app doesn't require assignment (§13.5).
- Tenant policies (e.g. Conditional Access) may still force earlier re-authentication.
- After sign-in the user lands on the Dashboard, or on the page they originally requested.
- Sign-ins, sign-outs and access denials are **not** written to the history log.

### 4.4 Protection of the admin API
- **Authorization is enforced by the server** on every admin API call (role checks). Hiding a button in
  the GUI is never the protection.
- **CSRF**: the session cookie is SameSite=Lax, and every state-changing admin API call must carry a **CSRF
  token** known only to our GUI page. (The TV API uses client certificates and no cookies, so it needs
  no CSRF protection.)
- **Security headers**: a Content-Security-Policy; the GUI may not be embedded in frames on other sites
  (clickjacking). Both protect the GUI's pages, so **Caddy** sets them (agreed 2026-12-11); the server's
  own `/api/` answers carry `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`.
- **Order of checks** on every `/api/` call except the session and sign-in routes: a session (401
  `session.none`), then for `POST`, `PUT`, `PATCH`, `DELETE` the CSRF token and Go's cross-origin check
  (403 `csrf.invalid`), then the endpoint's role (403 `role.notAllowed`). Then (agreed 2026-12-14) the
  request's form (400), its fields (422 `validation`, every invalid field at once), the entity exists
  (404), its revision (409 `revision.conflict`), its state (409 `entity.archived`, `entity.active`),
  and last the rules against other data (409 `name.taken`, `delete.blocked`). The first that fails
  answers.
- **HSTS** (§3.4) and **optimistic locking** (§12.1).

---

## 5. Domain model

The logical model. The physical schema is an implementation decision (§16).

### 5.1 Rules for all entities
- **All entity IDs are UUIDs**, never reused. History snapshot references depend on this.
- Franchise, store, image-slot, TV and update plan each have a **`name`** (required) and an optional
  **`description`**.
- **Lengths**: names 1–100 characters, trimmed, no control characters; descriptions up to 2,000
  characters (agreed 2026-12-04).
- **Cleaning and characters** (agreed 2026-12-12): a character is a Unicode code point after NFC
  normalization; the GUI counts the same way. Names and descriptions are trimmed of Unicode
  whitespace at both ends, the no-break space included; an empty description is no description.
  Inside a name every run of spaces becomes one space. A name refuses control characters (tabs and
  line breaks too), line and paragraph separators and invisible format characters (zero-width
  space, bidirectional marks, soft hyphen), the zero-width joiner excepted: they would let two names
  look the same. A description refuses control characters other than line breaks and tabs.
- **Names are unique**, compared case-insensitively with **full Unicode case folding** (Cyrillic
  included, e.g. Ң/ң, Ө/ө, Ү/ү; the same for name search), within their scope:

  | Entity | Unique within | Counted for uniqueness | Not counted |
  |---|---|---|---|
  | Franchise | all franchises | active, archived | — |
  | Store | its franchise | active, archived | — |
  | Image-slot | its franchise | active, archived | — |
  | TV | its store | active, archived | revoked, expired |
  | Update plan | plans of its kind (menu / app) | all (plans have no status) | — |

- Uniqueness is checked on create, rename, move, registration, and un-archive with a new parent. On a
  clash, the **Move** and **Un-archive** dialogs let the user change the name in the same step (logged
  as `renamed`).
- Every entity carries a **revision number** for optimistic locking (§12.1).
- **Created / last changed** (time + user) are **not stored fields**: the GUI reads them from the
  history log (§12.1).

### 5.2 Franchise
| Field | Notes |
|---|---|
| id | UUID |
| name, description | name unique across all franchises |
| menu plan | **required**; the default menu plan when created (§5.11). Governs its placeholder sets and its slots without a plan of their own |
| status | active \| archived |
| revision | optimistic locking |

Owns its stores, its image-slots and up to two placeholder sets (landscape, portrait).

### 5.3 Store
| Field | Notes |
|---|---|
| id | UUID |
| name, description | name unique within its franchise. **No** address, contact or store number. |
| franchise | exactly one |
| status | active \| archived |
| revision | optimistic locking |

### 5.4 Image-slot
| Attribute | Notes |
|---|---|
| id | UUID |
| franchise | owner; the slot is shared across all stores of the franchise |
| name | e.g. "Burgers board"; unique within the franchise |
| description | optional |
| orientation | landscape \| portrait. **Locked at creation**, can never be changed. |
| status | active \| archived |
| version | the newest entry of its version register; bumped on every image change (upload, replace, remove, rollback) |
| live version | the version TVs are served; behind `version` while a change is pending (§6.8) |
| menu plan | optional; without one, the franchise's plan applies |
| revision | optimistic locking |

- Holds images in **its own orientation only**, one per size: **1080p required** (from creation on),
  768p and 720p optional (§7.1).
- Image changes go live when its update plan releases them: at once, or at the plan's next time (§6.8).

### 5.5 Version register (slots and placeholder sets)
- One register per slot and one per placeholder set. **Separate from the history log.**
- Every upload, replace, remove or rollback creates a **version**: the file for each size present
  (a whole-set snapshot), date, user.
- The slot's `version` (or the set's version) points to the newest entry, its **live version**
  to the one TVs are served. They differ while a change is pending (§6.8); versions that never went
  live stay in the register (marked "discarded" if they were discarded).
- **Rollback** to any earlier version (except an empty-set version, §7.4) creates a new version with
  that version's set of files. That includes versions that never went live (discarded, or superseded while pending); the Versions tab
  marks them as such (agreed 2026-12-05).
- Old files are kept so versions can reference them: a slot's until the slot is deleted; a placeholder
  set's until the franchise is deleted (also after the set is removed).
- Removing a whole placeholder set creates an **empty-set version** (§7.4).

### 5.6 Placeholder set
- At most one **landscape** and one **portrait** set per franchise; both optional.
- Treated like an image-slot of that orientation: same sizes, same version register, same rollback and
  warnings, same serving rules. No name, description or status of its own (derived); it is frozen while
  its franchise is archived.
- Exists only with a **1080p** image; 768p and 720p are optional.

### 5.7 TV record
| Field | Notes |
|---|---|
| id | UUID |
| name | required; unique within the store (case-insensitive; revoked and expired TVs don't count) |
| description | optional |
| store | required. Cleared **only** on revoked records whose store was deleted; the GUI then shows "Store: *deleted*". |
| franchise | not stored: the store's franchise |
| rotation | 0° / 90° / 180° / 270°; set by a manager or admin |
| language | System default \| English \| Русский \| Кыргызча; default "System default"; set by a manager or admin (§11.13) |
| slot | optional; when it can be set and when it is cleared: §6.6. A change takes effect at once (§6.8) |
| app plan | **required**; at registration the default app plan unless an Admin picks another; set by Admins. Governs when new app versions are released to it (§11.12). The time it was set is kept, for the outdated-version rule (§12.3) |
| status | active \| archived \| revoked \| expired |
| resolution | the resolution the TV displays menus at (§10.7), reported at registration and with every re-check; read-only |
| display path | video layer or normal view, with the reason for a normal view (§11.7), reported with every re-check; read-only |
| display path setting | automatic (default) \| normal view; set by Admins, also at registration; part of the display info (§11.7) |
| launcher mode | off (default) \| on; set by Admins, also at registration (agreed 2026-12-08); part of the display info (§11.3; agreed 2026-12-07) |
| home app | reported by the TV with every re-check: whether the app is the TV's default home app (yes/no); read-only |
| Android ID | from the registration request |
| device model | from the registration request; refreshed on re-key. Informational only: some firmwares report a different model name from one boot to the next (P2, 2026-12-07) |
| app version | reported by the TV with every request |
| update waiting | reported by the TV with every re-check: the version of a downloaded update that waits for someone at the TV to confirm Android's dialog, if any (§11.12; agreed 2026-12-08); read-only |
| permissions | reported by the TV: "Display over other apps" yes/no; "Install unknown apps" yes/no |
| connection | online / offline, last seen; the **connection gaps** with their causes (§10.7), kept at least a week |
| menu visible / hidden / screen off | reported by the TV on every change and with every re-check, with its durations (§10.7) and the time of the last change (for "hidden > 30 minutes") |
| current certificate | fingerprint, cert code, expiry date |
| pending renewal | at most one: signed but not used yet; identified by fingerprint |
| latest expiry ever issued | (derived) needed to delete a revoked record at the right time |
| registration | date, user, request code |
| waiting re-key request | if any (§9.7) |
| revision | optimistic locking |

- There is **no "slot archived" field**: the GUI derives it from the assigned slot's status.

### 5.8 Registration request (pending or re-key)
| Field | Notes |
|---|---|
| request ID | returned to the TV; identifies its SSE stream |
| code | prefix of the public-key fingerprint |
| public key / certificate request | signed on approval |
| Android ID, device model, Android version, display resolution (§10.7), app version | self-reported by the TV |
| network address | where the request came from |
| first seen, last contact | contact = a request or an open stream; drives the 7-day expiry |
| outcome | open / approved / dismissed / expired / replaced (derived) |

- **Kind**: a **re-key request** if its Android ID belongs to an **active or archived** TV, otherwise a
  **pending request**. If the old record is revoked, deleted or expires meanwhile, the request becomes a
  pending request.

### 5.9 Dismissed device
Android ID (identifies the device), device model (for display), code, date, dismissed by.

### 5.10 App version (APK)
Version (Android version code decides "higher", derived), version name, upload date, uploaded by, file
(≤ 200 MB), and its **SHA-256 hash** (computed at upload; sent with the APK so the TV can check its
download, §11.12). The App updates page shows how many TVs run each version.

### 5.11 Update plan
Two kinds with the same fields: **menu update plans** (managers and admins) and **app update plans**
(Admins only). Agreed 2026-12-05.

| Field | Notes |
|---|---|
| id | UUID |
| kind | menu \| app |
| name, description | name unique among plans of its kind |
| schedule | **at once**; **one-off**: one date and time, in the future when set; or **recurring**: at least one weekday and at least one time of day. Entered in the viewer's local time zone, **stored in UTC**, executed at that UTC moment, shown to each viewer in their local time zone (§3.7, §12.1). For a recurring plan the conversion can shift the weekday (Monday 02:00 at UTC+6 = Sunday 20:00 UTC) |
| released versions | **app plans only** (agreed 2026-12-09): every app version released on the plan, with the time it was released. Recorded when it happens, never worked out again from the schedule (schedules are edited, plans created later). A **new** app plan starts with the version the default app plan has released at that moment (§11.12) |
| revision | optimistic locking |

- **Default plans**: one per kind, created with the system, schedule **every day at 21:00 UTC** (03:00
  in Bishkek, UTC+6) to begin with (agreed 2026-12-09; before: at once): the
  **default menu plan** (every franchise starts on it) and the **default app plan** (every TV
  starts on it). Their name, description and schedule can be edited, but the schedule can only be **at
  once or recurring**. They can **never be deleted**.
- Plans are **global**, not per franchise.
- **No archiving**: a plan exists or is deleted (agreed 2026-12-05; the one exception to "archive
  first, then delete", §1.4). Its history survives through snapshot references (§8.5).
- **Deleting a plan that is in use** is allowed. The delete dialog names a **replacement** of the same
  kind (the default plan preselected) for the franchises (menu plans) or TVs (app plans) that use it;
  slots that use it go back
  to their franchise's plan. Pending changes then follow the plan that applies (§6.8); the dialog says
  how many go live at once because of that.
- A **one-off** plan is **deleted automatically** by the System once it has run; what used it moves to
  the default plan of its kind (slots: back to their franchise's plan).

### 5.12 Session
Session id (a UUID, for logs), the SHA-256 of its cookie (the cookie itself is never stored), Entra
object ID of its user, current role (none, for the Not authorized page), expiry (7 days, fixed),
encrypted refresh token, CSRF token, time of the last role check, time of the next refresh (§4.3;
agreed 2026-12-11). A user may have several sessions, one per browser. Short-lived **sign-in
attempts** (§4.3) are kept beside them.

**Users** (agreed 2026-12-12): Entra owns the users; the server keeps a table of the users it has
seen: object ID, display name as the last sign-in or refresh gave it, and when. Both write it, with
the session, in one transaction. Sessions refer to it; it is never deleted. It lets history show a
user's current name beside the recorded one (§8.5).

### 5.13 History entry
See §8.3.

### 5.14 Status overview
| Entity | Statuses | Transitions |
|---|---|---|
| Franchise, store, slot | active, archived | created → active ⇄ archived → deleted (Admin) |
| TV | active, archived, revoked, expired | registered → active ⇄ archived. Active → revoked (Admin revokes). Archived → revoked (Admin deletes it, or its store or franchise is deleted). Active or archived → expired (certificate expiry passes). Revoked → deleted automatically when the latest certificate issued to it expires. Expired → deleted (Admin, or together with its store). |
| Registration request | open, approved, dismissed, expired, replaced | §9.5–§9.9 |
| Dismissed device | dismissed | → un-dismissed (Admin) |
| Update plan | — (no status) | created → deleted (users moved to a replacement). One-off plans are deleted automatically after they run. The two default plans are never deleted |

---

## 6. Lifecycle rules: archive, delete, move, assign

### 6.1 Archiving
- Any franchise, store, slot or TV can be archived and un-archived by managers and admins.
- **Archived entities are ineligible for any new assignment**: an archived slot can't be assigned to a
  TV; an archived store can't receive TVs (registration or move); an archived franchise can't receive
  stores or slots (create or move).
- **Cascade**:
  - Archiving a **store** also archives all its (active) **TVs**.
  - Archiving a **franchise** does **not** cascade. If it has active stores, slots or TVs, the GUI
    **warns but does not block**. Its children stay active and keep working; they are listed under
    Dashboard → Needs attention.
  - Archiving a **slot** that is assigned to TVs is allowed. The TVs **keep the assignment** and show the
    placeholder ("Menu archived"; GUI: "Slot archived").
  - Archiving a **TV** does **not** revoke its certificate: it still connects, receives events and
    renews its certificate normally. It is not served menu images, but can get its franchise's
    placeholder. It shows "Display inactive".
- Archiving a **franchise** has no effect on its TVs.

### 6.2 Archived entities are frozen
- Only **Un-archive** and (Admins) **Delete** are available. No edits, moves, image uploads, rotation or
  slot changes.
- This includes an archived franchise's **placeholder sets**: its still-active TVs keep showing them; the
  franchise must be un-archived to change them.
- **Exceptions** on an archived TV, maintenance rather than edits (the TV stays archived): **Replace
  certificate** (approving a re-key request), and switching **launcher mode off** (Admins; agreed
  2026-12-08), so that an archived TV can always be given back to its own launcher (§11.3).
- App updates still reach archived TVs under their app plan (§11.12): an update is not an edit.
- Cascaded effects of actions on *other* entities still apply to frozen ones (derived): e.g. moving a
  store unassigns the slots of its archived TVs too, and deleting a slot clears it from archived TVs.

### 6.3 Un-archiving
- Allowed for all entities. It **never cascades** (un-archiving a store doesn't un-archive its TVs).
- Revoked and expired TVs can't be un-archived: they are final states, not archived ones.
- **Under an archived parent**, the user must pick an **active parent** in the same dialog:
  - a TV whose store is archived → an active store;
  - a store or slot whose franchise is archived → an active franchise.

  The usual move rules apply (§6.5: slots get unassigned when the franchise changes). Logged as
  `unarchived` + `moved`. If the name
  clashes in the new parent, the same dialog lets the user change it (logged as `renamed`).
- An un-archived TV whose slot was deleted in the meantime shows "No menu assigned".

### 6.4 Deletion
- **Admin only.** **Two-stage**: only archived entities can be deleted. (Update plans are the exception
  to both: deleted directly, menu plans also by managers, §5.11.)
  - Exception: **expired TVs** can be deleted directly (they can't be archived).
  - **Revoked TVs** have no Delete button: they are deleted **automatically** once the latest
    certificate issued to them has expired.
- **Blocking**: deletion is blocked until **all dependants are archived**. Revoked and expired TVs never
  block. The Delete button is disabled, with a tooltip saying what blocks it.

  | Deleting | Blocked by |
  |---|---|
  | Franchise | any active store or slot of it, or active TV in its stores |
  | Store | any active TV in it |
  | Slot | any **active** TV still assigned to it (the tooltip names them). A TV stops blocking when it is **archived**, **assigned another active slot**, or **unassigned**. Expired TVs don't block; revoked TVs already have no slot. |
  | TV | nothing, once archived (or expired) |

- **Cascades** (when nothing blocks):
  - **Franchise** → deletes its stores (and their TVs, as below), its slots (with their version
    registers and files) and its placeholder sets (with their files).
  - **Store** → its TVs:
    - **archived** TVs are **revoked**, and kept as **standalone revocation records** (outside the
      deleted hierarchy) until the latest certificate issued to them has expired, then deleted
      automatically. Their **store reference is cleared** (the GUI shows "Store: *deleted*"); the TV's
      History tab still shows the old store and franchise names through the history snapshots;
    - **already revoked** TVs: store reference cleared, kept the same way;
    - **expired** TVs are deleted together with the store.
  - **Slot** → deletes its version register and all its image files. The slot is **cleared from the
    archived and expired TVs** still pointing at it (each logged as `slot_unassigned`, caused by the
    `deleted` entry). History thumbnails are **not** deleted.
  - **TV (archived)** → its certificate is **revoked immediately**; the record is shown as **"revoked,
    scheduled for deletion"** and removed automatically when the latest certificate issued to it
    expires. Logged as `revoked` by the Admin, noting that it was scheduled for deletion (→
    `slot_unassigned` if it had a slot), and later `deleted` by the System user when it is removed.
  - **TV (expired)** → deleted immediately.
- History entries of deleted entities stay, with their snapshots (§8).

### 6.5 Moves
| Move | Target must be | Side effects |
|---|---|---|
| Store → another franchise | an active franchise | **Unassigns the slots of all its TVs.** Its TVs get new display info (franchise name) and a new placeholder set. The GUI warns before moving. |
| Slot → another franchise | an active franchise | **Unassigned from all TVs** it was assigned to. |
| TV → another store (the TV's **store** field) | an active store | The dialog always shows the **slot picker** (agreed 2026-12-08). **Same franchise**: the current slot is preselected and stays unless the user changes or clears it. **Another franchise**: the slot is **unassigned** (slots belong to a franchise) and nothing is preselected; the user may pick one of the new franchise's slots, otherwise the TV shows "No menu assigned". |

- Archived entities can't be moved (frozen), except through un-archiving under an archived parent
  (§6.3).
- Name clash in the target → the Move dialog lets the user change the name (logged as `renamed`).
- Logged as `moved` (old parent → new parent), plus one `slot_unassigned` per affected TV, caused by
  the `moved` entry.

### 6.6 Slot assignment
**Conditions** for assigning a slot to a TV (at registration or later):
- the slot is **active**;
- the slot belongs to the **TV's franchise**;
- the slot's orientation **matches the TV's rotation**: landscape ↔ 0° / 180°, portrait ↔ 90° / 270°;
- the TV is **active** (archived TVs are frozen; revoked and expired TVs can't get slots).

The slot is **optional at registration**, and a manager or admin can **unassign** it at any time. The
slot picker offers only active slots of the TV's franchise matching its orientation.

**Everything that clears a TV's slot:**

| Trigger | Logged as |
|---|---|
| Manual **Unassign** | `slot_unassigned` |
| TV moved to a store of **another franchise** (incl. un-archive into one), or its slot cleared in the move dialog | `slot_unassigned`, caused by the TV's `moved` (derived link) |
| TV rotation changed **across** orientations (0°/180° ↔ 90°/270°) | `slot_unassigned`, caused by `rotation_changed` (derived link) |
| Store moved to another franchise (incl. un-archive into another franchise) | one `slot_unassigned` per TV, caused by the store's `moved` |
| Slot moved to another franchise (incl. un-archive into another franchise) | one `slot_unassigned` per TV, caused by the slot's `moved` |
| Slot deleted | one `slot_unassigned` per archived / expired TV, caused by the slot's `deleted` |
| TV revoked (by an Admin, by deleting the TV, or by deleting its store or franchise) | `slot_unassigned`, caused by `revoked` |

**Not** clearing the slot:
- archiving the **slot** (the TV keeps it: "Slot archived" / "Menu archived");
- archiving the **TV**, its store or its franchise;
- moving the TV to another store of the **same franchise**, unless the user changes the slot in the
  dialog (agreed 2026-12-08);
- changing rotation **within** an orientation (0° ↔ 180°, 90° ↔ 270°): the TV prepares the picture
  again from its cached image (§11.7), no new download;
- certificate expiry (derived: an expired TV keeps its slot reference until the slot is deleted).

**GUI slot-state labels** (the TV shows neutral texts instead, §11.7):
- **"No slot assigned"**: registered without a slot, unassigned by hand, or unassigned automatically
  (TV moved to another franchise's store, orientation change, store or slot moved to another
  franchise).
- **"Slot archived"**: the assigned slot was archived without being unassigned first.

### 6.7 Operation reference
One row per operation: who may do it, what it requires, what it logs, and which SSE events go to TVs.
In the history column, "→" means "plus, caused by it". TVs that are offline catch up through their
re-check when they reconnect (§10.3).

**Update plans** (§6.8): image changes of slots and placeholder sets go live when their plan releases
them; a TV's slot changes always take effect at once. Their history entries are written
when the change is made; their events go to the TVs **when the change goes live**. With a plan set to
"at once" that is immediately, as before. An operation that discards pending changes (archive,
delete, §6.8) also logs one `pending_discarded` per discarded change, caused by it; one that makes them
go live (a plan changed to one whose schedule is "at once", a plan deleted with such a replacement, a
schedule edited to "at once") logs `released` per slot or placeholder set, caused by it, and sends that
change's events. **App plans** likewise (agreed 2026-12-08): an operation that changes the latest app
version released to a TV (its app plan changed, its plan deleted with a replacement, a one-off plan's
TVs moved to the default plan, its plan's schedule edited to "at once") sends that TV **app update
available**; its re-check then says whether it needs the update (§11.12). A version newly released on an
app plan (at the plan's time, at upload on an "at once" plan, or by a schedule edited to "at once") is
logged as `released` on that plan (agreed 2026-12-09).

**Franchise**
| Operation | Who | Requires | History | Events to TVs |
|---|---|---|---|---|
| Create | M/A | unique name; menu plan (the default menu plan preselected) | `created` | — |
| Rename | M/A | active; unique name | `renamed` | display info changed → all TVs in its stores |
| Edit description | M/A | active | `description_changed` | — |
| Change menu plan | M/A | active | `plan_changed` (old plan → new plan) | — (pending changes follow the new plan, §6.8) |
| Archive | M/A | active; warns if it has active stores, slots or TVs | `archived` | — |
| Un-archive | M/A | archived | `unarchived` | — |
| Delete | Admin | archived; all stores, slots and TVs archived (revoked / expired TVs don't block) | `deleted` → each store and slot `deleted`; TVs as in "Store → Delete" | certificate revoked → TVs revoked by it |

**Store**
| Operation | Who | Requires | History | Events to TVs |
|---|---|---|---|---|
| Create | M/A | active franchise; unique name in it | `created` | — |
| Rename | M/A | active; unique name | `renamed` | display info changed → its TVs |
| Edit description | M/A | active | `description_changed` | — |
| Move to another franchise | M/A | active; active target; unique name there (or rename in the dialog) | `moved` (+ `renamed`) → `slot_unassigned` per TV that had a slot | display info changed and placeholder changed → its TVs; assignment changed → TVs that had a slot |
| Archive | M/A | active | `archived` → `archived` per active TV | TV archived → those TVs |
| Un-archive | M/A | archived; if its franchise is archived, pick an active one (= move) | `unarchived` (+ `moved`, `renamed`, `slot_unassigned` as for a move) | as for a move, if it moved |
| Delete | Admin | archived; all its TVs archived (revoked / expired don't block) | `deleted` → archived TVs `revoked` (→ `slot_unassigned`); expired TVs `deleted` | certificate revoked → the newly revoked TVs |

**Image-slot**
| Operation | Who | Requires | History | Events to TVs |
|---|---|---|---|---|
| Create | M/A | active franchise; unique name; orientation; valid 1080p image | `created` → `image_uploaded` (1080p, with thumbnail); live at once, whatever the plan | — |
| Rename / edit description | M/A | active | `renamed` / `description_changed` | — (TVs don't show slot names) |
| Change menu plan (or back to the franchise's) | M/A | active | `plan_changed` | — (pending changes follow the new plan, §6.8) |
| Upload a missing optional size | M/A | active; valid image | `image_uploaded` | image changed → assigned TVs |
| Replace a size | M/A | active; valid image | `image_replaced` | image changed → assigned TVs |
| Remove an optional size (768p / 720p) | M/A | active; warning if TVs use that size | `image_removed` | image changed → assigned TVs |
| Roll back to a version | M/A | active; warning if that version lacks a size TVs use | `image_rolled_back` | image changed → assigned TVs |
| Release now | M/A | active; a pending change | `released` | image changed → assigned TVs |
| Discard pending | M/A | active; a pending change | `pending_discarded` | — |
| Move to another franchise | M/A | active; active target; unique name there (or rename) | `moved` (+ `renamed`) → `slot_unassigned` per TV | assignment changed → those TVs |
| Archive | M/A | active | `archived` | slot archived → assigned TVs |
| Un-archive | M/A | archived; if its franchise is archived, pick an active one (= move) | `unarchived` (+ move entries) | slot un-archived → assigned TVs (or the move's events) |
| Delete | Admin | archived; no active TV assigned | `deleted` → `slot_unassigned` per archived / expired TV still assigned | assignment changed → those TVs (derived) |

**Placeholder set** (requires an active franchise and, for images, the §7.2 checks; goes live per the franchise's menu plan, except a change that brings a set back while none of that orientation is live, §6.8)
| Operation | Who | History | Events to TVs |
|---|---|---|---|
| Upload 1080p (creates the set) | M/A | `image_uploaded`; live at once, whatever the plan, while no set of that orientation is live (§6.8) | placeholder changed → the franchise's TVs of that orientation |
| Upload / replace / remove an optional size | M/A | `image_uploaded` / `image_replaced` / `image_removed` | same |
| Replace 1080p | M/A | `image_replaced` | same |
| Remove the whole set (creates an empty-set version) | M/A | `placeholder_set_removed` | same |
| Roll back (also restores a removed set; not offered on empty-set versions) | M/A | `image_rolled_back`; restoring a set while none of that orientation is live: live at once, whatever the plan (§6.8) | same |
| Release now (a pending change) | M/A | `released` | same |
| Discard pending (a pending change) | M/A | `pending_discarded` | — |

**TV**
| Operation | Who | Requires | History | Events to the TV |
|---|---|---|---|---|
| Register (from a pending request) | M/A | open pending request; code checked on the TV; active store; unique name; optional valid slot; app plan, display path setting and launcher mode (the default app plan, automatic, off; Admins may pick others, agreed 2026-12-08) | `registered` (→ `slot_assigned` if a slot was set) | "approved" + certificate on its request stream |
| Rename | M/A | active; unique name | `renamed` | display info changed |
| Edit description | M/A | active | `description_changed` | — |
| Change store (move) | M/A | active; active target store; unique name there (or rename) | `moved` (+ `renamed`) → `slot_unassigned` if its slot goes (another franchise, or cleared in the dialog); `slot_assigned` if a slot was picked or changed in the same dialog (§6.5) | display info changed; assignment changed if the slot changed; placeholder changed if the franchise changed |
| Change rotation, same orientation | M/A | active | `rotation_changed` | display info changed (picture prepared again, no download) |
| Change rotation, other orientation | M/A | active | `rotation_changed` → `slot_unassigned` if it had a slot | display info changed; assignment changed; placeholder changed |
| Change language | M/A | active | `language_changed` (old → new) | display info changed |
| Change display path setting (automatic / normal view) | Admin | active | `display_path_changed` (old → new) | display info changed |
| Change launcher mode (on / off) | Admin | active; switching **off** also when archived (§6.2) | `launcher_mode_changed` (old → new) | display info changed |
| Assign / change slot | M/A | active; valid slot (§6.6) | `slot_assigned` (old slot or none → new slot) | assignment changed |
| Unassign slot | M/A | active; has a slot | `slot_unassigned` | assignment changed |
| Change app plan (also for many TVs at once from the TV list) | Admin | active | `plan_changed` (app) | app update available, if that changes the latest version released to it (§11.12) |
| Archive | M/A | active | `archived` | TV archived |
| Un-archive | M/A | archived; if its store is archived, pick an active one (= move) | `unarchived` (+ move entries) | TV un-archived (+ the move's events) |
| Replace certificate (re-key) | M/A | waiting re-key request; code checked; **no connection with the old certificate open right now**; also allowed when archived | `certificate_replaced` (old cert code → new cert code) | "approved" + certificate on the request stream; connections using the old certificate are closed |
| Revoke | Admin | active | `revoked` → `slot_unassigned` if it had a slot | certificate revoked; connection closed |
| Delete (archived TV) | Admin | archived | `revoked` ("scheduled for deletion") → `slot_unassigned` if it had a slot; later `deleted` by System | certificate revoked; connection closed |
| Delete (expired TV) | Admin | expired | `deleted` | — |

**Registration requests, devices and app**
| Operation | Who | Requires | History | Effect on the TV |
|---|---|---|---|---|
| Dismiss | M/A | open **pending** request (re-key requests can't be dismissed) | `dismissed` | "dismissed" on its request stream |
| Un-dismiss | Admin | dismissed device | `undismissed` | none; the TV retries on its next app start |
| Upload APK | Admin | our package name; our signing key; higher version; ≤ 200 MB | `app_uploaded` (previous → new version) → `released` per "at once" app plan | app update available → each TV at its app plan's release: at once on an "at once" plan (§11.12) |

**Automatic (System user)**
| Trigger | Effect | History |
|---|---|---|
| A TV with an active certificate asks for renewal | sign it; keep it as the pending renewal | `certificate_renewed` (old expiry → new expiry) |
| A TV's certificate expiry date passes | TV → **expired**; open connections closed | `certificate_expired` |
| The latest certificate issued to a revoked TV expires | record deleted | `deleted` |
| A pending or re-key request has had no contact for 7 days | request expired | `request_expired` |
| A plan's release time arrives | its pending changes go live; app updates are released to its TVs (§6.8, §11.12) | `released` per slot or placeholder set that changed; for an app plan, `released` when a newer version is released on it |
| A one-off plan has run | plan deleted; its franchises (menu) or TVs (app) move to the default plan of its kind, its slots back to their franchise's plan; TVs whose latest released app version changes get app update available | `deleted` (plan) → `plan_changed` per entity |

### 6.8 Update plans: holding and releasing changes
Agreed 2026-12-05. The TVs know nothing of plans: the server holds changes and sends the usual
notifications when they go live. **Nothing is pushed or downloaded ahead of time.**

**Which plan applies**
| Change | Plan |
|---|---|
| A slot's images (upload, replace, remove a size, rollback) | the slot's menu plan, or else its franchise's |
| A placeholder set's images (incl. removing the whole set) | its franchise's menu plan |
| A new app version for a TV | the TV's app plan (§11.12) |

Everything else takes effect at once: names, descriptions, rotation, language, moves, archiving, the
automatic unassignments they cause, and **every change of a TV's slot** (assign, change, unassign; TVs
have no menu plan, agreed 2026-12-05). Also at once, whatever the plan: a **new slot's first image** (no
TV shows the slot yet, and it would have nothing live otherwise), and a change that **brings a
placeholder set back while no set of that orientation is live**: the upload that creates it, also
after a removed set (agreed 2026-12-08), or a rollback that restores a removed set (agreed 2026-12-08,
spec review). The TVs it concerns have only the text screen meanwhile.

**Pending and live**
- A change under a plan whose schedule is **at once** goes live immediately: the behaviour without plans.
- Otherwise the change is made and logged at once but stays **pending**: the slot's new version waits
  while TVs keep being served the **live** version. Several changes before a release pile up; only the
  newest goes live, the ones in between stay in the version register.
- **A plan is an internal event** (agreed 2026-12-05): when its time arrives, every pending change
  governed by it, directly or through inheritance, goes live. Until then nothing changes. **Inheritance
  is worked out when the event fires**: a slot without its own plan goes with the plan its franchise has
  at that moment.
- At that time the server makes the pending versions live and sends the events of §6.7 (image changed,
  placeholder changed). A TV always shows its slot's **live version**.
- **A slot assigned to a TV looks as if it had always been assigned** (agreed 2026-12-05): the TV shows
  the slot's live version at once and from then on follows the slot's plan like every other TV on it. A
  version still pending reaches it at the slot's release, never earlier.
- Releases due at the same moment go live together, in one transaction; the events are sent after it.
- Releases run **at or after** their time: the scheduler checks every minute, and after a server outage
  it releases everything overdue at start-up; several missed times of a recurring plan count as one
  release. A change counts for a release if it was saved before the release runs.
- TVs that are switched off when a change goes live (the stores switch them off at night, §1.3) get it
  when they are switched on, through the re-check: they show their cached picture until the new one is
  downloaded and prepared, up to about a minute (the download jitter, §10.5, plus preparation). With
  the default menu plan's nightly schedule (§5.11), that is the normal case.
- **A one-off plan always fires** (agreed 2026-12-05): if its time passes while the server is down, it
  fires **once** as soon as the server is back up, then is deleted as usual and what used it moves to the
  default plan; the normal flow applies from then on. The same holds for app plans.
- **Release now** and **Discard pending**: on the slot's page and the franchise's Placeholder tab, for
  anyone allowed to make the change itself. Logged as `released` / `pending_discarded`.

**What happens to pending changes**
| Event | Pending changes |
|---|---|
| The slot is **archived or deleted** | its pending images are discarded (agreed 2026-12-05) |
| The slot **moves** to another franchise | its pending images are **kept** and follow its new path: the slot's own plan, or else the new franchise's (agreed 2026-12-05) |
| The franchise is **archived** (its placeholder sets freeze) or **deleted** | its pending placeholder changes are discarded; deleting it also discards those of its slots |
| The plan of the slot or franchise is changed, or the plan is deleted (by a user, or a one-off plan after running) | they follow the plan that now applies; if its schedule is at once, they go live now. The confirmation dialog says how many changes that affects |
| The plan's schedule is edited | they move with it; changed to "at once", they **go live now**. The dialog says how many changes that affects |

Every discard is logged as `pending_discarded`, caused by the operation's entry. Un-archiving restores
nothing.

**App updates follow the same logic** (§11.12): a version uploaded at time *U* is released on a plan at
that plan's **first release time after *U*** (on "at once": at *U*). Each app plan records the versions
released on it and when (§5.11). Two exceptions release at once, whatever the schedule (agreed
2026-12-09): an upload while a plan has **released nothing yet** (a fresh deployment's first version,
like a new slot's first image), and an Admin's **Release now** on the plan's page, which releases the
newest upload on it. A TV that joins the plan later, by
registration or a plan change, gets every version already released on it at once: a plan change sends
it "app update available" (§6.7; agreed 2026-12-08), and a registration's first re-check tells it.

**Plan operations**
| Operation | Who | Requires | History |
|---|---|---|---|
| Create | M/A (menu), Admin (app) | unique name; schedule (a one-off time in the future) | `created` |
| Rename / edit description / edit schedule | same | — (default plans: at once or recurring only) | `renamed` / `description_changed` / `schedule_changed` (old → new) |
| Delete | M/A (menu), Admin (app) | not a default plan; a replacement plan for its franchises (menu) or TVs (app) | `deleted` → `plan_changed` per franchise, slot or TV that used it |
| Release now (app plan; agreed 2026-12-09) | Admin | an upload newer than the plan's released version | `released` on the plan (previous → new version); "app update available" to its TVs |

---

## 7. Images: slots, placeholders, serving

### 7.1 Sizes
| Size | Landscape | Portrait | Required |
|---|---|---|---|
| 1080p | 1920×1080 | 1080×1920 | yes |
| 768p | 1366×768 | 768×1366 | optional |
| 720p | 1280×720 | 720×1280 | optional |

- A slot or placeholder set holds **one image per size**, in **its own orientation only**.
- No TV exceeds 1080p; larger panels (e.g. 4K) get 1080p and scale it up themselves.

### 7.2 Upload validation (slot and placeholder images)
- Formats: **JPEG and PNG only**.
- Dimensions must **exactly** match one of the sizes above, in the target's orientation (derived: and
  the size of the card it is uploaded to). Anything else is rejected.
- Maximum file size **20 MB** (APK uploads: 200 MB, §11.12).
- Dimensions are read from the **file header before decoding**, so a crafted file can't exhaust memory.
  They are checked on the **stored pixels**.
- Also rejected:
  - JPEGs with a non-default **EXIF rotation**;
  - **CMYK** JPEGs (often not decodable on Android);
  - **animated** PNGs.
- **PNGs with transparency** are accepted; transparent areas are shown as **black** on the TV (matching
  the black bars) and in the GUI previews and thumbnails, so the preview matches the TV.
- The GUI's image cards accept drag & drop; invalid files are rejected by these rules.

### 7.3 Slot images
- A slot is **created with its 1080p image** (a slot never exists without it). 768p and 720p can be
  added later.
- **Upload / Replace** for every size; **Remove** only for the optional 768p and 720p. The 1080p image
  can be replaced but never removed.
- **Versions are whole-set snapshots**: every upload, replace or remove creates a new version of the
  full set of sizes; **rollback** restores a whole set and creates a new version.
- Every change bumps the slot's `version` and writes a history entry with a thumbnail. When it goes
  live (at once, or at its update plan's release, §6.8), the slot's live version moves and the assigned
  TVs get **image changed**.
- Removing an optional size makes the TVs that used it fall back to the next larger size.
- **Warnings** (in the list and on the detail page):
  - **Fallback warning**: the slot is assigned to TVs whose size class has no exact-size image (they get
    a larger one and downscale it). Not shown for 4K TVs (they are in the 1080p class).
  - **Rollback warning**: rolling back to a version that **lacks a size currently used by a TV**.
  - **Remove warning**: removing a size **currently used by a TV**. Those TVs would fall back to a
    larger size.
  - (derived) "TVs" here means the assigned active TVs; archived TVs aren't served menu images.
  - The warnings are worked out for the state that will go live, including pending changes.
- Archived slots are frozen: no image changes.

### 7.4 Placeholder sets
- **Entirely optional.** Each franchise can have up to **two sets**: one **landscape**, one
  **portrait**, each treated like an image-slot of that orientation.
- Within a set: **1080p required** (the set exists only with it); 768p and 720p optional and removable
  individually.
- A set can be **removed entirely**: the TVs of that orientation fall back to the text screen. This
  creates an **empty-set version** in the set's register. The Placeholder tab keeps showing a removed
  set's **Versions** with **Rollback**, so the set can be restored. Empty-set versions themselves have
  **no Rollback** (they stay listed as "Set removed"; **Remove set** does that).
- Each set has its own **version register** (whole-set snapshots) with **rollback**, and the same
  fallback, rollback and remove warnings as slots.
- Uploaded and managed by managers and admins on the franchise's **Placeholder** tab: one row of size
  cards per orientation.
- Frozen while the franchise is archived; its active TVs keep showing it.
- Served with the same selection rules as slot images (§7.5); rotated by the TV.
- Cached on the TV and pushed via SSE like the menu image (§10).
- Changes go live per the **franchise's menu plan** (§6.8), except a change that brings a set back
  while none of that orientation is live: the upload that **creates** a set, or a **rollback** that
  restores a removed one. It goes live at once, like a new slot's first image (agreed 2026-12-08).
- Old files of a set are kept until the **franchise** is deleted, also after the set is removed, so its
  versions can still be rolled back.
- **When a TV shows its placeholder**:
  - it has **no slot assigned**;
  - its **slot is archived**;
  - the **TV itself is archived**;
  - its menu image **hasn't been downloaded and prepared yet** (§11.7).
- If the franchise has **no set for the TV's orientation**, the TV shows the **text fallback** instead
  (§11.7).

### 7.5 Size class and serving
- The TV reports its **resolution** (the one it actually displays menus at: through the video layer, the
  panel's, §11.7) at registration and with **every re-check** (§10.7); the server stores it on the TV
  record and updates it when it differs.
- **Size class**, by the reported resolution's **shorter side**, regardless of orientation:
  - ≤ 720 → **720p**;
  - ≤ 768 → **768p**;
  - anything larger → **1080p**.
- The server serves the **smallest available size ≥ the TV's class** from the **live** version of the
  TV's slot (720p → 768p → 1080p; pending changes aren't served, §6.8). 1080p always exists, so there is always an answer.
- Examples:

  | Panel | Class | Slot has | Served | Fallback warning |
  |---|---|---|---|---|
  | 1920×1080 | 1080p | any | 1080p | no |
  | 3840×2160 (4K) | 1080p | any | 1080p (TV scales up) | no |
  | 1366×768 | 768p | 1080p, 768p | 768p | no |
  | 1366×768 | 768p | 1080p only | 1080p | yes |
  | 1280×720 | 720p | 1080p, 768p | 768p | yes |
  | 1024×768 | 768p | 1080p, 768p | 768p (TV adds black bars) | no |
  | 1280×800 | 1080p | any | 1080p (TV downscales, black bars) | no |

- Placeholders use the same rule, from the set of the TV's orientation.
- The server serves images **upright, as uploaded**, labelled with their **file hash** (§10.4). There is no
  server-side rotation or resizing.
- The **TV rotates** the image to its rotation (0/90/180/270, received from the server), **scales** it
  to the screen and shows it full-screen. Panels that aren't exactly 16:9 get **black bars**: the image
  is never cropped or stretched. It does this once per image and setting and shows the result through
  the video layer where that is sharper, otherwise in a normal view (§11.7).
- A rotation change within the same orientation (0° ↔ 180°, 90° ↔ 270°) needs **no new download**: the
  TV prepares the picture again from the cached image, showing the old one meanwhile.

### 7.6 Thumbnails
- At upload, the server makes **one thumbnail per uploaded file** (every size of slot and placeholder
  images), about **320 px on the long side**.
- The same thumbnail serves as the **GUI preview** (slot list, Versions tab per size, TV serving info,
  slot picker, image cards) and as the **history entry's** thumbnail. Full images (up to 20 MB) are
  loaded only when a single image is opened.
- History entries for image changes point to the thumbnail of the **new** image (for `image_removed`:
  of the removed image). The entry records which size. For `image_rolled_back`: the **1080p** of the
  restored version.
- Thumbnails are stored **separately** from slot images and are **never deleted**, not even with the
  slot, so the history keeps a visual trace after the slot and its version register are gone.
- Making thumbnails is the server's only image processing.

### 7.7 File lifetime
| Files | Deleted when |
|---|---|
| Slot images (all versions) | the slot is deleted (also by its franchise's deletion) |
| Placeholder images (all versions) | the franchise is deleted (not when a set is removed) |
| History thumbnails | never |
| Uploaded APKs | never (derived from "everything is kept forever") |

---

## 8. History log

### 8.1 Scope
- **Separate from the image version register.**
- Records changes to **franchises, stores, TVs and slots**; **image changes** of slots and
  placeholders; **pending requests and dismissed devices**; **certificate events** (registration,
  renewal, replacement, revocation, expiry); **app uploads**; **update plans**, and releases and discards
  of pending changes.
- **Not** logged: sign-ins, sign-outs and access denials. Also not logged (derived): the creation of
  registration requests, and what TVs report (connection, menu visible / hidden / screen off, app version,
  permissions). Connection gaps are kept separately, for a limited time (§10.7).

### 8.2 Actions
| Action | Applies to | Old → new |
|---|---|---|
| `created` | franchise, store, slot, update plan (TVs use `registered`; placeholder sets start with `image_uploaded`) | — |
| `archived` / `unarchived` / `deleted` | all (update plans: only `deleted`, also by the System for a one-off plan that has run) | — |
| `renamed` | all | old name → new name |
| `description_changed` | all | old text → new text |
| `moved` | store (→ another franchise), TV (→ another store), slot (→ another franchise) | old parent → new parent |
| `slot_assigned` | TV | old slot (or none) → new slot |
| `slot_unassigned` | TV | old slot → none |
| `rotation_changed` | TV | e.g. 0° → 90° |
| `language_changed` | TV | e.g. System default → Кыргызча |
| `display_path_changed` | TV, by an Admin | automatic ↔ normal view |
| `launcher_mode_changed` | TV, by an Admin | off ↔ on |
| `registered` | TV. References the request code; name, store, rotation, language, app plan, display path setting and launcher mode are part of this entry. A slot set at registration is logged as `slot_assigned`, caused by `registered`. | — |
| `revoked` | TV, by an Admin; also when caused by a deletion | — |
| `certificate_expired` | TV; by the System when the expiry date passes | — |
| `certificate_renewed` | TV; by the System on automatic renewal | old certificate expiry → new certificate expiry |
| `certificate_replaced` | TV; re-key request approved by a manager or admin | old cert code → new cert code |
| `app_uploaded` | app (APK), by an Admin | previous version → new version |
| `dismissed` / `undismissed` | pending request / device | — |
| `request_expired` | pending request (also re-key requests) | — |
| `image_uploaded` | slot, placeholder | none → new version (size added) |
| `image_replaced` | slot, placeholder | old version → new version |
| `image_rolled_back` | slot, placeholder | current version → restored version |
| `image_removed` | slot (optional sizes), placeholder | old version → new version (size removed; thumbnail of the removed image) |
| `placeholder_set_removed` | placeholder | the removed set (orientation) |
| `schedule_changed` | update plan | old schedule → new schedule |
| `plan_changed` | franchise or slot (menu plan), TV (app plan): set by a user, or caused by a plan's deletion (by a user, or by the System for a one-off plan) | old plan → new plan |
| `released` | slot, placeholder: a pending change went live, by the System at the plan's time or by a user with Release now (a direct action). It references the change it released (the newest, if several piled up). App plan (agreed 2026-12-09): a newer app version was released on it, by the System at the plan's time, by an Admin with Release now, or caused by an upload (on an "at once" plan, or one that has released nothing yet) or a schedule edited to "at once" | live version → new one (app plan: previous → new app version) |
| `pending_discarded` | slot, placeholder: by a user with Discard pending, or caused by an archive or deletion | the discarded version |

Entries for changes made under a plan whose schedule isn't "at once" note the plan and the time they
are due to go live.

### 8.3 Entry fields
| Field | Notes |
|---|---|
| id | entry id |
| timestamp | UTC |
| action | §8.2 |
| entity_type / entity_id / entity_name | the subject (snapshot) |
| franchise_id / franchise_name | owning franchise (snapshot); empty for franchise entries |
| store_id / store_name | owning store (snapshot), for TV entries |
| user_id / user_name | Entra object ID + display name at the time; the fixed **"System"** user for automatic actions (`certificate_expired`, `certificate_renewed`, `request_expired`, automatic deletion of revoked records, releases at a plan's time, one-off plans deleted after running) |
| caused_by_entry_id | the triggering entry for cascades; empty for direct actions |
| old_value / new_value | snapshots (id and/or text) |
| image_size | image entries only: 1080p / 768p / 720p (plus the orientation for placeholders) |
| thumbnail | image entries only: reference to the stored thumbnail (§7.6) |

Stored (agreed 2026-12-12): everything the History page filters on is a column of its own (time,
action, the entity's type, id and name, franchise, store, user). Action-specific data is in a
structured **`details`** field instead of columns of its own: the image size and orientation, the
thumbnail, a plan's name and the time a change is due, a request code, the settings given at
registration. `old_value` / `new_value` are a text (names, descriptions), a reference `{id, name}`
(a parent, a slot, a plan), or absent for none. The System is an entry without a user; the GUI shows
"System" in the chosen language. The entity's name is its name after the action (for `deleted`, the
last one); a folded copy of it serves name search, which finds old names through the entries that
recorded them (`created`, `renamed`).

### 8.4 Cascades
- Cascaded effects are logged **one entry per affected entity**, linked to the triggering entry through
  `caused_by_entry_id`.
- Examples: store archived → each TV `archived`; store or slot moved → each TV `slot_unassigned`; TV
  revoked → `slot_unassigned`; slot deleted → each archived / expired TV `slot_unassigned`; slot set at
  registration → `slot_assigned` caused by `registered`.
- (derived) All entries of one operation are written in the same transaction as the change itself.
- The complete list of entries per operation: §6.7.

### 8.5 Snapshot references
- **No hard database links**: every reference stores **id + name snapshot**, so entries survive
  deletion. History is one unified table for all entities (decision: §15).
- At display time the GUI **resolves the ids**:
  - **live entity** → link to its page + its **current** name; if it was renamed since, both are shown,
    e.g. "Store 'Downtown #12' (now 'Uptown #12')";
  - **deleted entity** → the snapshot name, marked *deleted*, without a link.
- This applies to **every reference** in an entry: subject, franchise, store, user, old/new values.
- Resolved (agreed 2026-12-12) by a second lookup: for a page of entries, the ids of each kind are
  looked up in one query per kind; an id not found is deleted, a different name was renamed since.
  Current user names come from the users table (§5.12); a user is never shown as deleted.

### 8.6 Viewing
- A **History tab** on every entity's detail page. Franchise and store pages have an
  **"include stores/TVs/slots"** toggle.
- A **global History page** with filters: entity type, franchise, store, action, user, date range, and
  a **name search** that finds deleted entities through their snapshots. It is the only place to see
  the history of deleted entities.
- **Recent activity** on the Dashboard: the last ~10 entries.

---

## 9. TV authentication & registration

TVs authenticate with **client certificates** (mutual TLS). The server runs the CA that signs them.

### 9.1 Private CA
| Item | Key location | Lifetime | Signs / notes |
|---|---|---|---|
| **Root CA** | **offline** | ~20 years | Signs both intermediates. Its certificate is **built into the APK**; replacing it needs an app update. |
| **Server intermediate** | **offline** | ~5 years | Signs only the server's TLS certificate. Marked **server-auth only**. |
| **TV intermediate** | server (secrets folder) | ~5 years | Signs TV certificates (registration, renewal, re-key). Marked **client-auth only**. Replace it **≥ 180 days** before it expires. |
| **Server TLS certificate** | server (secrets folder) | **2 years** | Renewed **manually** with the offline server intermediate. The server loads the new one from the secrets folder **without a restart**; TVs pick it up on their next connection. |
| **TV certificates** | TV | **180 days** | §9.10 |

- TV ↔ server TLS uses **only this private CA**; the TV app trusts nothing else. The server presents its
  **full chain**: server certificate → server intermediate → root.
- Both intermediates have **pathLen=0**: they can't create further CAs.
- **Replacing the TV intermediate**: during the overlap the server **trusts both**; the old one is
  dropped once the last certificate it issued has expired (≤ 180 days). With the dated file names
  (§3.6; agreed 2026-12-09) a replacement only adds and deletes files, never renames one: the new pair
  is added and the server restarted; the server trusts every unexpired TV intermediate in the folder
  and signs with the **newest** (latest issue date); the old pair is deleted after the overlap. The
  server **refuses to start** if a TV certificate still in use was issued by an intermediate missing
  from the folder (deleted too early, it would lock those TVs out), and the Dashboard shows when the old
  pair can be deleted.
- **Replacing the server intermediate** needs **no app update**, because the TV checks the
  intermediate's role, not its key (§9.3).
- **A leaked TV intermediate** needs no emergency (agreed 2026-12-08): it can't impersonate the server
  (the TV's role check rejects it, §9.3), and a TV certificate signed with it is never on record, so
  the server answers "unknown" (§9.2). Replace it the normal way, with the overlap above: renewals move
  every TV to the new one within 90 days, and the old one is dropped after at most 180 days.
  Distrusting the old one at once would cut off every TV: its handshake would fail, which the TV can't
  tell from a network error, and its certificate is still valid by server time, so it would never
  re-register.
- Expiry warnings appear under Dashboard → Needs attention (§12.3).

### 9.2 TLS on the TV listener
- Connections **without** a client certificate are accepted **only** for the **registration endpoint**
  (pending and re-key requests and their SSE streams) and the **public time endpoint**. Every other TV
  endpoint requires a valid client certificate that is on record.
- Checks, in order:
  1. **TLS handshake**: accepts any client certificate **signed by a trusted TV intermediate** and **not
     expired**. Expired certificates are rejected here.
  2. **Record check**: the certificate must be the TV's **current** certificate or its **pending
     renewal**, matched by **fingerprint**. A valid CA signature and expiry date alone are not enough.
  3. Anything else gets an **explicit answer**: **"revoked"** (its record is revoked) or **"unknown"**
     (no record, e.g. after a database restore). The server **never** answers "expired".
- Why explicit answers: a handshake failure looks like a network error to the TV, which would then just
  keep retrying.
- The server **closes open connections** whose certificate has **expired**, been **revoked**, or been
  **replaced** by a re-key; an open TLS session would otherwise outlive these events.
- **Limits per network address**: the registration endpoint accepts **20 requests per minute**; at most
  **20 open pending streams**. The time endpoint is not counted in these; it has its own limit of
  **60 requests per minute** per address (configurable, agreed 2026-12-04).
  - All three limits are **settings in the server configuration** (defaults 20, 20 and 60). Raise them
    when stores reach
    the internet through **one shared address** (central firewall, VPN): then all TVs count as one
    address, e.g. at the first rollout or when TVs re-register after a database restore.
  - A TV refused because of a limit treats it like a **network error**: it retries with the usual
    backoff and keeps showing its code.

### 9.3 How the TV checks the server
- The chain must be valid up to the **built-in root** and be **exactly** root → intermediate → server
  certificate.
- That intermediate must be **marked as the server intermediate** (checked by role, not by a pinned
  key).
- Only the **expiry ("not after")** of each certificate in the chain is checked, against the TV's
  **last known server time** (§9.4), never its own clock. **"Not before" is ignored**: the last known
  server time lags behind real time, so a newly issued server certificate or intermediate would look
  "not yet valid" and lock out fresh TVs and TVs that missed the switch. Authenticity comes from the
  signature chain to the built-in root, not from the dates (the same approach as Roughtime or NTS
  clients bootstrapping their clock).
- **Never an older server certificate** (agreed 2026-12-08, closing O17): the TV remembers the "not
  before" of the newest server certificate it has accepted (persisted, only ever moves forward,
  survives data wipes, like the last known server time) and refuses a server certificate whose "not
  before" is earlier; the same date is accepted. It compares two certificates' dates with each other,
  never with a clock, so the lag of the last known server time doesn't matter. Before the first
  contact nothing is remembered. A refused certificate fails the handshake, which the TV treats like
  a network error (retry with backoff, §10.5). It covers the server certificate, not the
  intermediate. Why: a copy of a leaked server key stops working on every TV that has reached the real
  server once since a new server certificate was put in place (§9.14, §13.1).
- Hostname verification against the built-in TV hostname (derived).

### 9.4 Server time
- **Every server response** (including the registration endpoint, the time endpoint and SSE heartbeats)
  carries the **server's current time**. It is trustworthy because the connection is authenticated
  against our root.
- The TV judges its **own certificate's dates against server time**, never against its own clock,
  which may be wrong after a power cut or when network time is blocked.
- **Fresh server time only**: the TV judges expiry and renewal only when it has a fresh server time
  (derived: one received on its current, working connection). Until then (e.g. starting up while the
  server is unreachable) it just shows its cached content.
- **Last known server time**: stored persistently on the TV; **only ever moves forward**. Before the
  first contact it starts at the **APK's build date**. The TV checks the server chain's **expiry**
  against it (§9.3). (derived) It survives data wipes.
- **Public time endpoint**: no client certificate needed; not counted in the registration rate limit.
  When its main connection fails, the TV asks it for the time. If the server is reachable but the TV's
  certificate has expired by that time, the TV re-registers. (An expired certificate is rejected in the
  handshake, which would otherwise look like a network error.)
- The server host's clock **must be synced via NTP**.
- **Accepted risk**: if the server clock ever jumped far **ahead**, TVs would treat their certificates
  as expired and re-register, and their last known server time would stay in the future (possibly
  rejecting the real server certificate later; recovery = reinstalling the app). Considered unlikely
  with NTP; there is no TV-side safeguard.

### 9.5 Registration
1. On first launch (or after a wipe), the TV generates a **key pair** and a **certificate request** and
   persists both. Every TV key (registration and each renewal) is an **EC P-256** key generated in the
   **Android Keystore**: on most devices hardware-backed, and the private key **can't be exported**,
   not even by our app. Keys are created **without Keystore validity dates** (those would be checked
   against the TV's own clock, which is never trusted); validity comes only from the certificates,
   judged by server time. Clearing the app's data or reinstalling it deletes the key too (= the "lost
   key pair → re-key request" case, §9.7).
2. It sends the request to the **registration endpoint**, together with its **Android ID**, device
   model, Android version, **display resolution** (§10.7) (and app version). The server returns a **request ID**.
3. The TV opens an **SSE stream for that request ID** on the registration endpoint. While it waits, it
   shows its **code** (a prefix of its public-key fingerprint; there is no certificate yet), with its
   Android ID below in a smaller font.
4. The request appears in the GUI under **Pending** with the same code, so the user can match request
   and physical TV.
5. A manager or admin checks the code on the TV's screen and **registers** it: name, description,
   store, rotation, language, optionally a slot, and (Admins; managers get the defaults) the app plan,
   display path setting and launcher mode. The server **signs the certificate**.
6. The server pushes **"approved"** with the signed certificate. The TV closes the stream, stores the
   certificate, and from then on authenticates with it (main SSE connection, re-check, §10). A
   successful registration also clears the TV's **revoked flag**.

- The request stream follows the main connection's **heartbeat and reconnect** rules. An open stream
  counts as **contact**.
- Whenever the stream is (re)opened, the server **immediately sends the outcome** if the request was
  already approved or dismissed, so a TV that was offline at that moment still gets it.
- Anyone could open a stream for someone else's request ID. Harmless: the certificate is useless
  without the TV's private key, and "dismissed" reveals nothing.
- A **pending key pair, request and code are persisted** on the TV: after a reboot it resumes with the
  same ones, so no duplicate pending entries appear.
- (derived) If the server no longer knows the request ID (e.g. it expired), the TV sends its persisted
  request again and gets a new request ID.

### 9.6 Device identity: the Android ID
- Each TV sends its **Android ID** (`Settings.Secure.ANDROID_ID`) with every registration request. It
  survives reinstalls and app-data clears; only a factory reset changes it.
- Since Android 8 it is **tied to the app's signing key**: **the APK signing key must never change**,
  or every TV gets a new Android ID (§11.15).
- The server **stores the Android ID and device model** for every registered TV, and for every
  **dismissed** device (the Android ID identifies it; the model is for display).
- Pending requests carry the **Android ID, device model, Android version, display resolution** and the
  **network address** they came from.
- **Rules**:
  1. At most **one active or archived TV** per Android ID.
  2. **Revoked and expired** records may share an Android ID with anything.
  3. At most **one open request** (pending or re-key) per Android ID. A new request with a **different
     key** replaces the old one; one with the **same key** is the TV reconnecting to its request.

### 9.7 Re-key requests
A request whose Android ID belongs to an **active or archived** TV.
- **When it happens**: a genuine TV only sends one after **losing its key pair** (app data cleared or
  app reinstalled). A factory reset gives a new Android ID, so that device shows up as a new pending
  device instead.
- **Where it appears**: **not** under Pending, but on that **TV's detail page**: "A device with this
  Android ID is requesting a new certificate — code ABCD-EFGH". It is also listed under Dashboard → **Needs
  attention** while it waits.
- **Approval**: a manager or admin checks the code on the physical TV and clicks **Replace
  certificate**:
  - the server signs the new key; the old certificate is rejected from then on (open connections with
    it are closed); any pending renewal is discarded;
  - the **record stays the same**: name, store, rotation, slot, history;
  - **device model and resolution are refreshed** from the request;
  - logged as `certificate_replaced` (old cert code → new cert code).
- **Disabled while the old TV is online**: a genuine re-key can't still be online with the old
  certificate, so such a request must be forged or cloned. Here "online" means **a connection with the
  old certificate is open right now**, without the Dashboard's 5-minute grace period, so the button is
  enabled as soon as the old connection is gone.
- **On the TV** it is **indistinguishable from a pending registration**: same request ID and SSE
  stream; no flags, no message. The existing TV record isn't touched until approval.
- **Expiry**: after **7 days** without contact (`request_expired`). It **can't be dismissed**.
- **Archived TVs**: allowed too (maintenance, not an edit; the exception to "frozen"). The TV stays
  archived.
- **Old record gone**: if the old record is **revoked, deleted or expires** meanwhile, the request
  **moves to the Pending tab**; the TV's stream stays open and the code stays the same.

### 9.8 Dismissal
- Managers and admins can **dismiss** (= reject) a **pending** request. Logged as `dismissed`.
- Dismissal is **permanent per Android ID**: the server stores the dismissed device and refuses all
  further requests from it until an **Admin un-dismisses** it (`undismissed`).
- The TV is told **"dismissed"** and shows **"Registration rejected"** plus its code, and stops sending
  requests. It **retries on the next app start**, and is refused again while still dismissed.
- Refused requests from a dismissed device are **not listed as pending and not logged again**.

### 9.9 Request expiry
- Pending and re-key requests **expire after 7 days without contact** from the TV (`request_expired`,
  System).

### 9.10 Certificate lifetime and renewal
- TV certificates are valid **180 days**.
- **Renewal is due from day 90** (90 days before expiry). The **TV keeps track of it itself**, from its
  certificate dates and **server time**. The server doesn't announce renewal.
- When due, the TV **generates a new key pair** and sends a **renewal request** over its authenticated
  connection.
- The server **signs renewals automatically** if the TV authenticated with an **active** (valid,
  unrevoked) certificate. Logged as `certificate_renewed` (System).
- **Only certificates on record are accepted**: per TV the server keeps the **current** certificate and
  at most **one pending renewal** (signed, not yet used), identified by fingerprint.
- Once the TV **first connects with the new certificate**, it becomes current and the server **rejects
  the old one** from then on.
- **Lost replies**: if the TV never receives its renewed certificate, it simply asks again. The newly
  signed certificate **replaces** the pending renewal; the earlier one is forgotten and rejected like an
  unknown certificate. That is harmless, because its key was already replaced.
  - (derived) The TV sends one renewal request at a time and only uses the certificate that matches the
    key it generated last; otherwise it could present a forgotten certificate and get "unknown".
- **Revocation and re-key discard any pending renewal.**
- Archived TVs renew normally.
- If renewal keeps failing, the Dashboard flags the TV when its certificate expires within 30 days
  (§12.3).

### 9.11 Certificate expiry
- **Server side**: the TV record is marked **expired automatically** when its certificate's expiry date
  passes, even if the TV never connects again (`certificate_expired`, System). Open connections are
  closed. The record is **kept**, greyed out in the GUI. Expired is a **final state**, distinct from
  archived: it can't be un-archived or renewed; it can **only be deleted** (Admin, or together with its
  store).
- **TV side**: the TV **decides itself** whether its certificate has expired, using fresh server time.
  The server treats expired certificates as invalid (rejected in the handshake) and never sends an
  "expired" reason.
- If expired, the TV **clears all its data** (§11.9) and **registers automatically** like a fresh TV
  (new key pair, new request, code on screen). There is no Register button in this case.
- The device is **set up from scratch as a new TV** (store, rotation, slot); nothing is carried over from
  its old record. (Its new request is a pending request: the old record is expired, §9.6 rule 2.)

### 9.12 Revocation
- An **Admin** can revoke an active TV's certificate. Deleting an archived TV, or the store or franchise
  of archived TVs, revokes them too.
- A revoked TV can no longer connect or renew. The server sends **"certificate revoked"** over SSE and
  closes the connection; later connection attempts get the answer **"revoked"**.
- The server's record is **kept, marked revoked** (greyed out in the GUI), so that the TV keeps getting
  "revoked": it stops and shows a **Register** button. Without the record the certificate still wouldn't
  become valid again (only certificates on record are accepted), but the TV would get "unknown" and
  silently re-register into Pending.
- Revocation **discards any pending renewal**. The record is kept until the **latest certificate ever
  issued** to it has expired, then **deleted automatically** (`deleted`, System). Revoked records can't
  be deleted by hand before that.
- Revoked is a **final state**, distinct from archived: it can't be un-archived or renewed.
- On revocation the TV's **slot reference is cleared** (`slot_unassigned`, caused by `revoked`).
- If the device registers again, it is set up as a new TV.
- TV-side behaviour: §11.9.

### 9.13 The "unknown" answer
- Given when the record check finds **no record** for a certificate, e.g. after restoring an older
  database (the certificate journal limits this, §3.9).
- The TV then behaves **like expired**: it clears all its data and **re-registers automatically**. It
  reappears under Pending, or as a re-key request if a record with its Android ID still exists.
- An attacker can't trigger this: only our authenticated server's answer causes it.

### 9.14 Threat model
- Registration requests are **self-reported**: Android ID, model, resolution and key can all be forged.
  The defence is the **human code check** against the physical TV. There is no hardware key attestation.
- A forged request approved by mistake would gain little: menu images and names, nothing on the admin
  side.
- A re-key request can't be approved while the old TV is online (sign of a clone or a forgery).
- Nobody else can use a stolen pending stream: the certificate needs the TV's private key.
- The registration endpoint is rate-limited, and pending streams are capped per network address.
- The Android ID is shown only on the registration screen and in the GUI, never in the overlay that
  customers see.
- A leaked TV intermediate can neither impersonate the server nor produce an accepted TV certificate;
  it is replaced with the normal overlap (§9.1).
- A leaked **server TLS key** (it lives in the secrets folder and so in the backups) would let anyone
  between a store and the server pose as the server: show any picture, or answer "revoked" / "unknown"
  and make TVs wipe themselves. It can't install an app (Android accepts only updates signed with our
  key). The answer is a **new server certificate at once** (§13.1): every TV that reaches the real
  server once from then on refuses the old one (§9.3). TVs that don't reach it stay exposed until the
  old certificate expires (≤ 2 years). Replacing the key alone, or the server intermediate, wouldn't
  help without that check (agreed 2026-12-08, closing O17).
- TV private keys live in the **Android Keystore** and can't be exported, so copying the app's files
  (e.g. via adb) doesn't yield a usable key; Android app backup is disabled (§11.1).
- **Staging** (agreed 2026-12-09) has its own private CA, its own APK signing key (kept in GitHub) and
  its own package name (§14.6). A leak of any of them reaches only the staging test TVs: a staging app
  trusts only the staging root, the production server trusts only its own TV intermediate and its own
  records, Android updates an app only with the same package name and key, and the production server
  accepts only APKs with the production package name and key. Production's security never rests on
  the app's signing key anyway: the TV protocol is public, and anyone can write a client; what counts
  is the client certificate, issued only after the code check.
- **The TV installs only its own package** (agreed 2026-12-09): a downloaded APK with another package
  name is discarded, so a compromised server or a mistaken upload can't make a TV install a different
  app (Android itself would install it as a second app). A check of what it installs, like the hash
  check, not a decision of the TV's.

---

## 10. TV ↔ server protocol

### 10.1 Logical endpoints (TV listener)
| Endpoint | Client certificate | Purpose |
|---|---|---|
| Registration request | none | Submit a key + certificate request with Android ID, device model, Android version, display resolution (§10.7). Returns a request ID, or "dismissed". |
| Request stream (SSE) | none | Outcome of one request: "approved" (with the certificate) or "dismissed"; heartbeats. |
| Time | none | The server time. Used when the main connection fails. |
| Main stream (SSE) | required | Events (§10.2) and heartbeats. |
| State (re-check) | required | §10.3 |
| Menu image | required | Conditional download (§10.4): the TV sends the hash it has; "not modified", or the TV's current menu image labelled with its file hash; refused if the TV is archived, has no slot, or its slot is archived. |
| Placeholder image | required | Conditional download, like the menu image: the placeholder for the TV's orientation and size class, or "none"; never refused for slot reasons. |
| Certificate renewal | required | New key / request → signed certificate (kept as the pending renewal). |
| Reports | required | Menu visible / hidden / screen off (§10.7, §11.11). |
| APK | required | The app version released to this TV, with its hash (§11.12). For the one-time reinstall right after registration: the version the TV runs, if the server has it (agreed 2026-12-09). |

- All TV endpoints are **versioned**; the TV sends its **app version with every request**; every
  response carries the **server time**.
- Authenticated endpoints answer **"revoked"** or **"unknown"** when the record check fails (§9.2).
- Paths, payloads, event names and error codes: (impl.).

### 10.2 Main SSE stream
Each registered TV (active or archived) keeps an SSE connection open, authenticated by its client
certificate. Events are **notifications, not pointers to files**:

| Event | Sent to a TV when |
|---|---|
| **image changed** | its slot's images changed: upload, replace, remove, rollback |
| **assignment changed** | it got a different slot, or its slot was unassigned |
| **display info changed** | its rotation, language, display path setting, launcher mode, name, its store's name or its franchise's name changed (TV renamed / rotated / language, display path setting or launcher mode changed / moved to another store; store renamed / moved to another franchise; franchise renamed) |
| **slot archived** | its slot was archived |
| **slot un-archived** | its slot was un-archived |
| **placeholder changed** | its franchise's set for its orientation was uploaded, replaced, removed (a size or the whole set) or rolled back; **or** its placeholder set changed: the TV or its store moved to another franchise, or its rotation changed across orientations |
| **TV archived** / **TV un-archived** | the TV itself was archived / un-archived |
| **certificate revoked** | its certificate was revoked; the server then closes the connection |
| **app update available** | a newer app version was released to it, at its app plan's time (at upload on an "at once" plan, §11.12); or an operation changed the latest version released to it (app plan changed, plan deleted with a replacement, a one-off plan's TVs moved to the default plan, schedule edited to "at once", §6.7) |

Events about image changes of slots and placeholder sets go out when the change **goes live** (§6.8),
not when it is made. Slot changes on a TV take effect at once.

- A **heartbeat about every 30 s** carries the server time. If none arrives for about 75 s (impl.,
  §16), the TV treats the connection as dead and reconnects. The server notices a TV that vanished
  through HTTP/2 pings (§14.2).
- **No safety-net polling.**

### 10.3 Re-check
- On **every (re)connect**, **after every SSE notification**, and on the TV's own triggers of §10.7
  (agreed 2026-12-08), the TV asks for its state:
  - archived or not;
  - slot state (assigned / none / slot archived);
  - display info;
  - **update available: yes / no**: whether a newer app version than the one the TV reports has been
    released to it (§11.12). The server compares; the TV doesn't.
  - **own version available: yes / no** (agreed 2026-12-09): whether the server holds an uploaded APK
    of exactly the version the TV reports. Used only for the reinstall right after registration
    (§11.12).
- The server identifies the TV by its client certificate.
- The re-check carries **no image information**: images are checked by **conditional download** (§10.4).
- After every re-check the TV runs the conditional downloads for its menu image (if assigned) and its
  placeholder, subject to the **download jitter** (§10.5). This also covers events missed while
  disconnected.

### 10.4 Downloads (conditional)
- Images are identified by the **SHA-256 hash** of the exact file (computed once at upload, §3.6).
- **Menu image**: the TV asks for "my menu image" and sends the **hash of the file it has cached**
  (HTTP `If-None-Match`), if any. The server refuses if the TV is archived, has no slot, or its slot is
  archived. Otherwise it picks the TV's slot, its live version (§6.8) and the size class (§7.5), and:
  - if that file's hash equals the TV's → **"not modified"** (HTTP 304, no body): the TV keeps its file;
  - otherwise → the file as uploaded, labelled with **its hash** (HTTP `ETag`).
- **Placeholder**: the same, through its own request; never refused for slot reasons. (derived) If the
  franchise has no set for the TV's orientation, the answer is "none" and the TV drops its cached
  placeholder.
- The question "do I need a new file?" and the download are **one request**, answered at the same
  moment: no race with an upload in between.
- **Why hashes, not version numbers**: versions are counted per slot (and per placeholder set), so two
  slots can be at the same number: a TV moved from slot A v3 to slot B v3, or to another franchise's
  placeholder, would wrongly keep its image. A file hash identifies the exact file. It also covers a
  changed size class after a re-key, and avoids downloads when only a size the TV doesn't use changed,
  or when the same file returns (rollback, the same image in another slot). Version numbers stay in the
  version register and the GUI.
- The TV writes every download to a **temporary file** and swaps it in only when complete: a broken
  download never replaces a working menu. Before the swap, the TV computes the file's hash and checks it
  against the **hash the server sent with the file**: a truncated or corrupted download is discarded and
  retried. Failed downloads are retried with the usual backoff.
- Cost: on every reconnect and image / placeholder event, each TV makes these two small requests even
  when nothing changed; a "not modified" answer is a few hundred bytes.
- **Changing vs dropping an image.** The server decides; the TV never deduces anything from names or
  rotations.
  - **Changed** (new version, another slot, changed placeholder, including another franchise's or
    another orientation's placeholder after a move or rotation change): the server notifies the TV;
    the TV downloads the new file, prepares its picture (§11.7), switches to it, then discards the old
    one. **The old image stays up until the new one is complete and prepared** (after a franchise move
    or rotation change that briefly means the old brand's or a sideways placeholder, for the download
    plus several seconds of preparation).
  - **Dropped**: only when **nothing replaces** the image. The server's message itself is the
    instruction, no separate "drop" is sent:
    - "assignment changed → none" (slot unassigned) → drop the menu image;
    - "TV archived" / "slot archived" → drop the menu image;
    - placeholder answer **"none"** (set removed, or no set for the TV's new franchise or orientation)
      → drop the placeholder.
  - TVs that were offline get the same signals from the download answers when they reconnect: "not
    modified" = keep, a new file = change, "none" / refused = drop.
- **APK**: §11.12.

### 10.5 Reconnect and jitter
- The TV **must reconnect** whenever the connection dies (except after revocation), with increasing
  backoff (≈ 1 s, 2 s, 5 s, 10 s, then every 30–60 s) **plus random jitter**, so that a restarting
  server isn't hit by all TVs at once. The pending request stream uses the same rules.
- **Network back** (agreed 2026-12-07): when Android reports that the TV's network is back (an address
  and a default route; Android's own internet check isn't waited for, since a store network may block
  it while our server is reachable), a connection that is **waiting to retry** doesn't wait out its
  backoff: it reconnects after a random delay within the **network-back window** (≈ 0–10 s), and its
  backoff starts again from the beginning. The window is a **setting of its own**, independent of the
  backoff, so a longer backoff later doesn't slow the return after a router reboot; it still spreads
  the TVs of all stores, whose routers reboot at about the same time. A connection attempt already
  under way is left to finish. (P2: a TV whose Wi-Fi came up during a backoff wait reconnected only a
  minute later without this rule.)
- **Download jitter** (agreed 2026-12-08): before the conditional downloads that follow a re-check
  (§10.3), the TV waits a random **0–60 s** whenever it **already shows a picture** (its menu or its
  placeholder). Many TVs get the same event at once (all TVs of a slot or a franchise), and after a
  router reboot or a server restart they all reconnect together. It downloads **at once** when it has
  **nothing to show yet** (only the text screen, e.g. right after registration), and after
  **"assignment changed"** and **"TV un-archived"**: changes to one TV (or one store's TVs), which take
  effect at once (§6.8). After "app update available", a random **0–10 minutes**. Exception: the first
  re-check right after registration downloads an available update **at once**, with no wait
  (installation right after registration, §11.12; agreed 2026-12-05). Registrations come one at a
  time, so no crowd forms.
- When the main connection fails, the TV also asks the **time endpoint** (§9.4).

### 10.6 How the TV reacts
| Event / re-check result | TV reaction |
|---|---|
| image changed | re-check; conditional download of the menu image after the download jitter (§10.5); switch to a new file when it is complete, verified and its picture prepared (§11.7) |
| assignment changed → new slot | download the new slot's image at once (no jitter, §10.5); keep showing the current image until the new one is complete and prepared |
| assignment changed → none | assignment state "none"; drop the cached menu image; show the placeholder with "No menu assigned" |
| display info changed | store the new display info; re-render the texts; on a rotation change within an orientation, prepare the picture again from the cached image (no download), showing the old one meanwhile; on a display path setting change, switch path (to the video layer: prepare first, showing the old picture meanwhile); on a launcher mode change, switch the app's home entry point on or off (§11.3) |
| slot archived | assignment state "slot archived"; delete the cached menu image (keep the placeholder); show the placeholder with "Menu archived" |
| slot un-archived | assignment state back to "assigned"; re-download the slot's image (after the download jitter, §10.5) and show it |
| placeholder changed | re-check; conditional download of the placeholder after the download jitter (§10.5); keep showing the cached one until the new one is complete and prepared, then switch. If the answer is "none", drop the cached placeholder (§10.4) |
| TV archived | set the persistent "archived" flag; delete the cached menu image (keep the placeholder); show the placeholder with "Display inactive" |
| TV un-archived | clear the flag; resume normal behaviour (re-check, download the menu at once, §10.5) |
| certificate revoked (event or "revoked" answer) | stop; don't reconnect; wipe all data except the revoked flag; show the Register button (§11.9) |
| "unknown" answer | wipe all data; register again automatically |
| registration refused by a rate limit or stream cap | treat as a network error: retry with backoff; keep showing the code |
| certificate expired (by fresh server time) | wipe all data; register again automatically |
| app update available | re-check; if it answers "update available: yes", after 0–10 min download the APK; install it automatically as soon as it is verified: its hash, and its package name is the app's own (§11.12) |
| re-check: "update available: yes" (e.g. after reconnecting) | the same: after 0–10 min download, verify, install |
| first re-check after registration | "update available: yes": download **at once** (no wait), verify, install once the app's screen is in front (after the home app selection, in launcher mode), within the setup window (Android's dialog, if it asks, opens by itself); "no": reinstall its own version once, the same way, if "own version available: yes" and Android doesn't already list the app as its own installer; otherwise nothing. Once the window has closed (10 minutes, or an app restart), the normal rules (§11.12) |

### 10.7 Reports from the TV
- **Menu visible / hidden / screen off**: whenever Android signals a change (§11.11), and with **every
  re-check** (agreed 2026-12-08: a report sent just before the Wi-Fi drops in standby can be lost). Each
  carries three durations from Android's elapsed-time clock, which keeps counting in standby and starts
  again at a boot (durations, so no clock of the TV's is involved, §9.4): the **time since boot**, the
  **time since the app started**, and **how long the screen has been on or off** (since the last change
  the app saw, or since it started).
- **App version**: with every request.
- **Permissions** ("Display over other apps", "Install unknown apps"): with **every re-check**.
- **Resolution**: in the registration (and re-key) request, and with **every re-check**. It is the
  resolution the TV **actually displays menus at** (agreed 2026-12-05): the panel's when the video path
  works (§11.7), otherwise the one the app can draw at (many TVs draw apps below the panel's resolution).
- **Display path**: video layer or normal view, with the reason for a normal view (§11.7), with **every
  re-check**; shown in the GUI.
- **Home app**: whether the app is the TV's default home app (§11.3), with **every re-check**; shown in
  the GUI.
- **Update waiting**: the version of a downloaded and verified update that waits for someone at the TV
  to confirm Android's dialog (§11.12), if any, with **every re-check**; shown in the GUI and listed
  under Needs attention (§12.3; agreed 2026-12-08).
- The TV **stores and compares nothing** for these reports: it always sends its current values, and the
  **server compares** them with its record and updates it (resolution → serving info and size class of
  the next download).
- **Extra re-checks** (agreed 2026-12-08), so that a change reaches the server at once rather than at
  the next reconnect. The TV re-checks, comparing nothing, whenever:
  - its screen comes back to the front after a screen of Android's or another app (settings, Android's
    home or install dialog, another app): a choice made there (home app, permissions) shows at once;
  - it switches its display path by itself (§11.7);
  - an update starts waiting for a confirmation (§11.12);
  - Android reports a display change (resolution).

  Without a connection at that moment nothing is lost: the re-check on reconnect sends the same.
- The server derives **online / offline** and **last seen** from the SSE connection: a TV counts as
  offline after **5 minutes** without one.
- **Connection gaps** (agreed 2026-12-08). While a TV is away, nothing tells why: in standby (both P2
  models drop the Wi-Fi), unplugged, and on but disconnected all look the same. Once it is back, its
  first re-check tells. For every gap between two connections, also one shorter than the grace period,
  the server works out the **cause**:
  - **powered off**: the TV booted during the gap (unplugged, switched off at the wall, a power cut);
  - **app restarted**: no boot, but the app started during the gap (after a standby that stopped it,
    §11.3, a crash or an update);
  - **standby**: the app ran throughout, and the screen was off for some or all of the gap;
  - **disconnected while on**: the app ran and the screen was on throughout: the menu was up, but
    changes couldn't reach it (a network problem near the TV).

  The time in gaps during which the app ran and saw the screen on is the TV's **screen-on time without
  a connection**. The server keeps the gaps for at least a week (impl.); the TV page shows the last one
  (§12.6), and Needs attention lists TVs with too much screen-on time without a connection (§12.3).

### 10.8 Versioning and compatibility
- TV endpoints are **versioned**, and the TV reports its app version with every request.
- The server stays **backward compatible** with older app versions (TVs not updated yet, pending TVs).
  Support for an old version is dropped only deliberately, once no TV runs it.
- **No minimum-version cutoff.**

---

## 11. TV app

### 11.1 Runtime model
- Kotlin, **Android 11+**. The Android version a TV reports can't be trusted: both P2 models report a
  version their build doesn't have (one "Android 16" with another phone's build fingerprint, one
  "Android 14" with an Android 9 build ID). Nothing in the app may depend on the reported version
  beyond the API level it runs on.
- **No device owner mode, no kiosk lock**: Home and the TV's own (OEM) settings stay reachable. Launcher
  mode (§11.3) keeps this: on the P2 firmwares the remote's Home key still opens the TV's own launcher.
- **Android app backup is disabled**: the app's data (certificate, display info, last known server
  time, …) is never backed up to the cloud and restored onto another device, which would create an
  accidental clone of a registered TV. A new or reset device always starts fresh.
- **Foreground service**: the connection, downloads, reporting and timers run in it. "Foreground" means
  high priority, not visible: it has no screen, and Android keeps it alive while another app is on
  screen. So the TV stays **online** and keeps receiving updates while someone is in the settings.
- **Service type "special use"**: Android 14+ requires a declared foreground-service type, and Android
  15 limits the "data sync" type to 6 hours a day (the TV would then go offline daily). The service is
  declared as **special use**, which has no time limit. Play-store review of that type doesn't apply:
  the APK is sideloaded. No effect on Android 11–13.
- **Screen kept on** while the app's screen is shown (no permission needed). Some brands have their own
  "auto power off without remote input" setting, which must be switched off once on the TV.
- **Never sluggish** (agreed 2026-12-07): the app's screens answer the remote at once, also on the
  slowest model. The main thread does no work that can take long: no file, network or Keystore access,
  no encoding, no laying out long texts (the PoC's log view blocked it for 0.8 s per line on the second
  model). Short stalls caused by Android itself right after a boot or an install are accepted.
- **Online** means: the TV is on (or in a standby that keeps the network), has network, and the service
  runs. Powered off or in a suspending standby → offline (after the 5-minute grace period).

### 11.2 Permissions (granted once per TV, in the settings or via adb)
| Permission | Needed for | Without it |
|---|---|---|
| **Display over other apps** | Android blocks background apps from bringing a screen to the front; this permission allows it, for **start on boot**, **screen on (wake from standby)**, **restart after a crash**, and **returning to the menu 15 minutes** after it left the screen | Everything else works, but someone must start or reopen the app by hand |
| **Install unknown apps** | Installing app updates (§11.12) | Updates can't be installed (derived) |

The TV reports both to the server; the GUI shows them under their own names ("Display over other
apps", "Install unknown apps": yes / no), not as "auto-start": on the P2 firmwares the menu comes back
without the first one (below).

Found in P2 (2026-12-07): on both models the "Display over other apps" settings screen **doesn't exist**,
so it can't be granted, yet bringing the menu to the front works anyway (boot, screen on, crash restart,
15-minute return). "Install unknown apps" is granted from the start on both. Where a firmware offers the
screens, grant them; where it doesn't, the TV's behaviour decides, and P2's checklist (§14.7) shows it.

### 11.3 Bringing the menu back
All of this lives in the foreground service:

| Trigger | What happens |
|---|---|
| The app's screen leaves the screen (screen still on) | The screen tells the service "hidden"; the service starts a **15-minute timer** and reports "hidden" |
| The TV's screen turns off (standby) | The service reports "screen off" and **pauses** the timer |
| It comes back earlier | The service cancels the timer and reports "visible" |
| The timer expires | The service brings the app's screen to the front |
| Boot | The boot-completed broadcast starts the service, which brings the screen up |
| Screen turns on (wake from standby) | Many TVs only go to standby when turned off, and wake to their home screen or last input. The service hears Android's "screen on" notification and brings the menu up at once (someone who wants another app switches to it; the 15-minute timer then applies) |
| Crash | The app's scheduled restart starts the service, which brings the screen up |

Bringing a screen to the front needs "Display over other apps"; a foreground service alone can't do it
(but see §11.2: the P2 firmwares allow it without).

**Standby that stops the app, and launcher mode** (P2, agreed 2026-12-07):
- Some firmwares **force-stop** every app except the home app about a second after the TV goes to
  standby (both P2 models: "force stop … from system"). Standby isn't a reboot (the uptime keeps
  counting), so no boot broadcast follows. A force-stopped app is in Android's "stopped" state: it gets
  no broadcasts (screen on, boot) and its alarms are cancelled, until a person starts it. Without
  launcher mode, **the staff start the app by hand after turning the TV on**; that is accepted.
- **Launcher mode** (per TV, set by **Admins**, default **off**; part of the display info): the app
  switches its own **home entry point** on (Android lists it as a home app) or off. The firmware spares
  the **default home app** from the standby force-stop, so the service keeps running in standby and
  brings the menu up when the screen turns on (P2: 0.4–2.9 s after the screen came on; the network and
  the streams back about 10–20 s later).
- **Off** works fully from the server: Android falls back to the TV's own launcher at once. It is the
  **Admins' fallback** whenever launcher mode causes trouble on a TV or a model; nobody needs to be at
  the TV. It can be switched off on archived TVs too (§6.2).
- **On** can only **offer** the app: Android lets no app make itself the default home app. Someone at the
  TV chooses it once (the TV's home app settings, or Android's own question which home app to use); the
  choice survives app updates, but switching launcher mode off and on again needs it again, and so does
  a wipe (§11.9). Until it is chosen, the staff screen offers **Set as home app** (§11.7), so a dismissed
  choice can be made later.
- **Right after registration** (agreed 2026-12-08, closing O16; order reversed 2026-12-09): if launcher
  mode is on (set by an Admin in the Register dialog, §12.8), the app opens the **home app selection**
  by itself, at once, the same screen as **Set as home app**: Android's home-role dialog where the TV
  has one, otherwise the TV's home app settings. Someone is at the TV then (§11.14). It comes
  **before** the installation right after registration (§11.12), which starts once the app's screen
  is back in front, so both open in the app run that completed the registration, inside its setup
  window, and the installation's restart simply ends the setup. It opens by itself only this once per
  registration; left without a choice, the "Setup unfinished" note and the staff screen remain.
- **Otherwise the app never asks by itself**: a dialog popping up over the menu would face the
  customers, and launcher mode switched on later is often switched on when nobody is at the TV. Someone
  chooses the app through the staff screen's **Set as home app**, prompted by the "Setup unfinished"
  note and Needs attention (§12.3). P2 saw two firmware behaviours when the entry point was switched
  on: one model fell back to Android's question which home app to use (at the next home request), the
  other kept its own launcher until the app was chosen in the settings.
- The home entry point **follows the persisted launcher mode**: the app sets it at every start and on
  every display info change. Without display info (before registration, after a wipe, §11.9) it is off
  (agreed 2026-12-08).
- The TV reports whether it is the default home app (§10.7); the GUI shows it.
- The remote's **Home key** still opens the TV's own launcher on the P2 firmwares (the firmware starts it
  directly), so Home and the TV's settings stay reachable (§11.1); the menu comes back after 15 minutes
  or at the next wake.

### 11.4 Persistent state on the TV
| Item | Set when | Cleared when |
|---|---|---|
| Key pair (Android Keystore, non-exportable, §9.5) + current certificate | registration, re-key approval, renewal | wipe (§11.9) |
| Renewal in progress: new key pair, then its certificate (derived) | renewal starts | the new certificate is in use; wipe |
| Pending registration: key pair, request, request ID, code | registration starts | successful registration |
| **Revoked** flag | revocation detected | **only** by a successful registration |
| **Archived** flag | the server says the TV is archived | the server says it's un-archived; wipe |
| **Assignment state**: assigned / none / slot archived | from the server | wipe |
| **Display info**: rotation, TV language, display path setting, launcher mode, TV, store and franchise names | from the server, at registration and on every change | wipe |
| Cached **menu image** + its hash | a download completes and is verified | replaced by a new one; TV archived; slot archived; slot unassigned (derived); wipe |
| Cached **placeholder** + its hash | a download completes and is verified | replaced by a new one; the server answers "none"; wipe |
| **Prepared picture** of each (encoded video, §11.7), with the image hash, rotation and display size it was made for | preparation finishes | the TV has switched to a newer one; its image is cleared; wipe |
| **Last known server time** | every server response (forward only) | never (derived) |
| **Newest server certificate date**: the "not before" of the newest server certificate accepted (§9.3) | every accepted connection (forward only) | never |
| Downloaded APK (derived) | download completes | after installing (derived) |

- All of this survives reboots, and app updates (derived: an update keeps the app's files; prepared
  pictures need not be made again).
- **Offline**: while the server is unreachable, the TV keeps showing the right cached image (menu or
  placeholder), also after a reboot. Both caches are updated the same way: SSE event, or the
  conditional download after the re-check on reconnect.
- "Dismissed" is **not** persisted: the TV retries on its next app start.
- "Slot archived" is kept in the assignment state; there is no separate flag.

### 11.5 Start-up behaviour
| State on start-up | Behaviour |
|---|---|
| Fresh (no data, no revoked flag) | Goes straight to registration: generate key pair, send request, show code. |
| Certificate expired (judged against **fresh** server time, i.e. only once the server is reachable; until then the TV shows its cached content) | Clears all data, then goes straight to registration like a fresh TV. |
| Revoked flag set | Shows a **Register** button; nothing is sent until it is pressed. |
| Pending request exists | Reuses the persisted key pair, request and code. If the revoked flag is set, the Register button is shown first, and pressing it re-sends the **same** request. |
| Dismissed (the server refuses the request) | Shows "Registration rejected" + code; stops sending until the next app start. |
| Registered, no flags | Shows the prepared menu picture (or the placeholder / text fallback per the persisted assignment state; "Loading menu…" if assigned but not downloaded and prepared yet); connects via SSE; re-checks. A cached image whose prepared picture is missing is prepared again (§11.7). |
| Registered, archived flag | Shows the placeholder / text fallback with "Display inactive"; connects; re-checks. |
| Registered, assignment state "slot archived" | Shows the placeholder / text fallback with "Menu archived"; connects; re-checks. |

- The revoked flag **survives reboots**. Pressing Register does **not** clear it; only a successful
  registration (a manager or admin signs the certificate) does.

### 11.6 What the screen shows (decision order)
1. **Not registered** → a registration screen (§11.7): code, Register button, or "Registration rejected".
2. **Archived flag** → "Display inactive". It wins over everything below, whatever the slot's state.
3. Assignment state **"slot archived"** → "Menu archived".
4. Assignment state **"none"** → "No menu assigned".
5. **Assigned, but no menu image downloaded and prepared yet** → "Loading menu…", until the first
   download succeeds (retried through the normal reconnect and re-check) and its picture is prepared
   (§11.7).
6. **Assigned, menu picture prepared** → the menu image.

In cases 2–5 the TV shows its **placeholder** for its orientation with the **diagnostic overlay**, or,
if there is no placeholder, the **full-screen text fallback**.

### 11.7 Screens and texts
| Screen | Content |
|---|---|
| Registration | The **code**; the **Android ID** below it in a smaller font |
| Register button | Shown when the revoked flag is set; nothing is sent until it is pressed |
| Registration rejected | "Registration rejected" plus the code |
| Menu | The menu image, full-screen |
| Placeholder | The placeholder image, plus the **diagnostic overlay** in the **bottom-right corner**: small text on a contrasting background so it stands out, with franchise, store, TV name and status text |
| Text fallback | Full-screen text: franchise, store, TV name and status text |
| Update needs confirmation | Only where Android insists on confirming an install (§11.12): a small note in the **bottom-left corner**, in the overlay's style (small text, contrasting background), e.g. "Update available: press OK to install" |
| Setup unfinished | Launcher mode on, but the app isn't the home app (§11.3): the same kind of note, e.g. "Setup unfinished: hold OK". Below the update note when both apply |
| Staging marker | **Staging builds only** (agreed 2026-12-09): a small permanent "STAGING" marker on every screen, and the label "Online TV Menu STAGING", so a staging app on the wrong TV is obvious at once (§14.6). Never in production builds |
| Staff screen | Opened by a **long press of OK** on any of the app's screens; closed by **Back** or after **30 s** without a key press. Shows: **pending actions**, each only while it applies: **Install update** (opens Android's confirmation for an update waiting for one) and **Set as home app** (launcher mode on, the app not the home app: Android's home-role dialog where the TV has one, otherwise the TV's home app settings, §11.3); a **read-only status**: TV name, store, connected or not, app version, home app yes / no; and **TV settings** (opens the TV's own settings). Nothing on it changes what the server decides (rotation, language, launcher mode, display path): it only completes what Android insists a person confirms (agreed 2026-12-07) |
- **No Android ID** in the overlay or the text fallback: those are visible to every customer. The
  Android ID is shown only on the registration screen (and on the GUI's TV detail page).
- The **staff screen** and the notes use the TV's language like every other text (§11.13: the per-TV
  setting, "System default" = the system language); it has no language selector. (derived) Its status
  shows only what the TV has: before registration, no TV or store name.
- **Neutral status texts** (they don't expose the architecture):

  | Case | Text |
  |---|---|
  | No slot assigned | "No menu assigned" |
  | Assigned slot archived | "Menu archived" |
  | TV archived | "Display inactive" |
  | Slot assigned, image not downloaded and prepared yet | "Loading menu…" |

- **Drawing**:
  - images are **rotated** to the TV's rotation (0/90/180/270), **scaled** down or up to the screen,
    and **fitted with black bars**: never cropped, never stretched; transparency is shown on black;
  - text (overlay, text fallback, the notes, the staff screen) is drawn **upright** for the TV's
    rotation;
  - on the staff screen the remote's **arrow keys follow the screen as drawn**, not the panel: on a TV
    rotated 90°, ▲ moves up the list the person sees (agreed 2026-12-08);
  - (derived) the registration screens, and the staff screen before registration, are drawn without
    rotation, since the TV has no display info yet.
- The TV uses its persisted display info for all of this, also while offline.
- **The screen stays on** while any of the app's screens is in front: its window keeps the screen on,
  so neither the screensaver nor the sleep timer starts. Found in P2 (2026-12-08): the second model's
  screensaver is set to start after 1 minute, and it stayed off for hours with the menu in front. With
  another app in front, the TV's own settings apply.

**Display through the video layer** (agreed 2026-12-05, after PoC P5). Many TVs draw apps below the
panel's resolution (the sample: 1280 × 720 on a 1920 × 1080 panel), but show decoded video on their own
hardware plane at the panel's resolution.
- **Preparing a picture**: when the TV gets a new menu image or placeholder, it draws it as described
  above (rotated, scaled, black bars, transparency on black) at its **display size**, **encodes** it as
  a one-frame video with its own encoder, and shows it through the **hardware video decoder**. This
  takes several seconds (6–10 s on the sample, which has only a software encoder) and runs **in the
  background**: the current picture stays on screen until the new one is ready, then the TV switches,
  without a black flash (P5: about 0.2 s).
- **Display size**: the panel's resolution when the video path works, never larger than the image
  received (a 4K panel gets the 1080p image, encoded at 1080p and scaled by the decoder). Sizes an
  encoder refuses (e.g. 1366 wide, not a multiple of 16) are padded and cropped on display (impl.).
  Whether a size is refused is found by **trying it**: the size limits Android reports for an encoder or
  decoder can't be trusted (P2, 2026-12-07: both models' software encoder claims to refuse every size
  used, even 1280 × 720, and encodes them all; a decoder that claims to refuse portrait sizes decodes
  them).
- **Only where it gains something** (agreed 2026-12-05, after the second TV model): if the TV's interface
  is already drawn at its display mode's size (e.g. 1280 × 720 on a 1280 × 720 output), the video layer
  can't be sharper. The TV then **prepares nothing** and shows the image in a **normal view** at the
  interface's size. It compares the two sizes itself, at every start: a local drawing decision, like
  the fallback below.
- **According to its capabilities**: a TV without a usable encoder, or whose video path fails, falls back
  to drawing the image in a normal view. It reports which path it uses and why (§10.7): **video layer**,
  or **normal view** because the interface is at the display size, there is no usable encoder, the video
  path failed, a picture failed to prepare, or the display path setting says so. The server only shows
  it.
- **A picture that fails to prepare** (e.g. the encoder runs out of memory on one image) is shown in a
  normal view instead; the TV tries the video path again on its next start and reports "normal view"
  meanwhile (agreed 2026-12-05).
- **Display path setting** (agreed 2026-12-05): per TV, **automatic** (the default) or **normal view**,
  set by Admins (§12.6) and sent with the display info. The TV can tell whether its encoder and decoder
  work, not whether the picture appears correctly on the video plane; "normal view" is the remedy for a
  model that shows it wrongly. The server decides, the TV follows.
- **Prepared once**: the prepared picture is **persisted** (§11.4), one per image (file hash) and display
  setting (rotation, display size). On every later app start the TV shows the prepared picture at once,
  without encoding again. It prepares again only when the image or a display setting changes, e.g. a
  rotation change within an orientation: from the cached image file, no download.
- The **first picture** (after registration, or after a wipe) has nothing to replace: the placeholder or
  text fallback with "Loading menu…" stays up until it is ready.
- The **status texts and the diagnostic overlay** stay in the normal interface layer, drawn on top of the
  video.

### 11.8 Reacting to the server's state
The event-by-event reactions are in §10.6. In addition:
- **TV archived** (told on connect or via SSE): the TV sets the persistent **archived flag**, deletes its
  cached **menu image** (keeps the placeholder) and shows the placeholder (or text fallback) with
  "Display inactive". On un-archive it clears the flag and resumes normal behaviour.
- **Slot archived** (told on connect or via SSE): the TV sets its assignment state to **"slot
  archived"**, deletes its cached menu image (keeps the placeholder) and shows "Menu archived". On "slot
  un-archived" it sets the state back to "assigned", re-downloads the slot's image and shows it.
- If both the TV and its slot are archived, **"Display inactive"** wins.
- A TV that is **offline** when it or its slot is archived keeps showing its menu until it reconnects,
  then catches up through the re-check.
- **Display info** comes with the registration and with every later change of rotation, language,
  display path setting, launcher mode, TV name, store name or franchise name.

### 11.9 Wiping data
| Situation | Cleared | Kept | Then |
|---|---|---|---|
| Certificate expired (by fresh server time) | everything: cached menu image and placeholder with their prepared pictures, display info, assignment state, flags, key pair, certificate | (derived) last known server time; the newest server certificate date (§9.3) | registers automatically like a fresh TV (no Register button) |
| Answer "unknown" | same as expired | same | same |
| Revoked (SSE event or "revoked" answer) | everything: cached menu image and placeholder with their prepared pictures, display info, assignment state, archived flag, key pair, certificate | the **revoked flag**; (derived) last known server time; the newest server certificate date | **no reconnect** (the exception to the reconnect rule); shows the Register button |

- Every wipe **switches the home entry point off** (agreed 2026-12-08): the display info goes, and with
  it launcher mode (§11.3), so the TV's own launcher is back and a revoked TV doesn't stay the home app
  with only its Register button. After registering again, launcher mode comes from the server like
  every setting: off on a new record unless an Admin sets it (also in the Register dialog, §12.8), as
  recorded on a kept one (re-key, §9.7, §9.13); either way someone chooses the app as home app again.

### 11.10 Certificate renewal and expiry on the TV
- With fresh server time, the TV checks its certificate dates:
  - from **day 90** (90 days before expiry), it renews (§9.10): new key pair → renewal request →
    stores the new certificate → reconnects with it;
  - **expired** → wipe and register again (§11.9).
- When the main connection fails, the TV asks the **time endpoint**, so it can recognise an expired
  certificate even though the handshake rejects it.
- Starting up while the server is unreachable: no judgement; the TV shows its cached content.
- (impl.) How often a failed renewal is retried.

### 11.11 Menu visible / hidden / screen off
- The TV reports one of three states whenever Android signals a change, and with every re-check, with
  the durations of §10.7 (agreed 2026-12-08). Two separate Android sources:
  - **screen on / off**: Android's "screen on" / "screen off" notifications (and whether the device is
    "interactive");
  - **our screen shown / not shown**: the app screen's own lifecycle.
- Combined in a fixed order:
  1. screen not on → **"screen off"**;
  2. screen on, our screen not visible → **"hidden"**;
  3. otherwise → **"visible"**.
- The GUI shows it with the connection, e.g. "Online · menu hidden (another app open)", "Online ·
  screen off".
- **Hidden** for **more than 30 minutes** → Dashboard → Needs attention (active TVs). **Screen off**
  doesn't count.
- While the screen is off, the **15-minute timer is paused**; when the screen turns on, the menu comes
  up at once (§11.3).
- Brands differ: a TV that cuts the network or suspends in standby goes **offline** instead; a
  "picture off" mode that Android still considers "screen on" counts as visible / hidden. A firmware
  that force-stops the app in standby (§11.3) makes the TV **offline** until the app runs again.
- P2 (2026-12-07): both models drop Wi-Fi in standby, so a TV in standby is **offline** after the grace
  period even in launcher mode, and back online within about 20 s of the wake. Once it is back, the
  server labels the gap (§10.7).
- Independently, the 15-minute timer brings the menu back where the TV lets it (with "Display over
  other apps", or without it as on the P2 firmwares, §11.2, §11.3).

### 11.12 App updates
- The **server distributes the APK**. An **Admin** uploads a new version on the **App updates** page.
  The server rejects it unless it has **our package name**, is signed with **our signing key**
  (fingerprint from the server config) and has a **higher version number**. Maximum **200 MB**. Logged
  as `app_uploaded`.
- **Release** (agreed 2026-12-05): every TV has an **app plan** (the default app plan unless an Admin
  picks another) and gets the new version at that plan's next time; on an "at once" plan, as soon as it
  is uploaded (§5.11, §6.8). Nothing is announced or downloaded ahead of that. The **latest app version
  released to a TV** is the newest version its plan has released. Each app plan **records** what it
  releases and when, as it happens (§5.11; agreed 2026-12-09): at the plan's time it releases the
  newest upload since its last release (if several uploads fall between two releases, the newest
  wins). A new app plan starts where the default app plan is. A version waiting for its release can't
  be held or cancelled: a newer upload overtakes it (agreed 2026-12-08). Every release on a plan is
  logged (`released`, §8.2).
- **At once, whatever the schedule** (agreed 2026-12-09): an upload while a plan has **released nothing
  yet** (a fresh deployment's first version, so TVs can be set up on day one), and **Release now** on
  the plan's page (Admins), which releases the newest upload on that plan.
- **The version to set TVs up with** (agreed 2026-12-09): each app plan's page offers its released
  version for **download** (Admins). An Admin gives a copy to whoever sets up TVs (§11.14). A copy from
  the server is always a version the server has, so the reinstall after registration works; an older
  copy is simply updated at registration.
- **Version** (agreed 2026-12-09): the app's version is the release in which `tv/` last changed
  (§14.1), e.g. version name `2026.12.8-1`, version code `2026120801`; it changes only when the app
  does.
- **Archived TVs update too** (agreed 2026-12-05): they stay connected, and an update is not a user's
  edit, so they follow their app plan like active TVs. Their app plan can't be changed while they are
  archived (frozen, §6.2), and Needs attention counts only active TVs.
- **The server compares, the TV follows** (agreed 2026-12-05): the server compares that version with the
  app version the TV reports with every request, and the re-check answers **"update available: yes /
  no"**. The TV never compares version numbers. The APK download serves the version released to that TV.
- At the release, and whenever an operation changes the latest version released to the TV (§6.7), the
  server pushes **"app update available"** to the TV via SSE; the TV re-checks and acts on the answer.
  Offline TVs get "update available: yes" in their re-check when they reconnect.
- The TV downloads the APK **in the background** (after a random 0–10 minute wait) while the menu keeps
  showing, and **verifies it against the hash the server sends with it** before installing it; a broken
  download is discarded and retried. It installs only an APK whose **package name is its own** (§9.14;
  agreed 2026-12-09); any other is discarded.
- The TV then **installs it automatically, at once**: nobody presses a button (agreed 2026-12-05). The
  TV keeps no schedule of its own. The spec sets no rule for release times (agreed 2026-12-05): users
  are asked verbally to avoid the stores' network maintenance time, and a TV that misses its release
  because the network is down updates when it reconnects (§1.4).
- **Silent installation**: the app installs through a PackageInstaller session marked "no user action
  required" (Android 12+). Android honours that only when the app itself installed the version being
  replaced. On the sample (P1, 2026-12-04) the first update after a USB install asked for confirmation;
  every later one was silent.
- Where Android still insists on a confirmation (on **Android 11** always; elsewhere the first update
  after sideloading), the TV shows the **"Update available"** note (§11.7) and Android's dialog opens
  only when someone presses OK on the remote: it never pops up by itself over the menu. If it is
  dismissed, the note stays, and OK, or **Install update** on the staff screen (§11.7), opens it again.
  On some models
  Android asks on **every** update, even when the app installed itself (the second TV model, P1,
  2026-12-05): there every update waits for someone to press OK. While an update waits, the TV
  **reports it** (§10.7, re-checking as soon as it starts waiting); the GUI shows it on the TV's page and
  Needs attention lists the TV, so it is clear where someone has to press OK (agreed 2026-12-08).
- **Installation right after registration** (agreed 2026-12-05): someone is at the TV during setup
  (§11.14), so that is when Android's confirmation costs nothing. On the TV's first connection with its
  new certificate, the re-check tells it whether an update is available on the app plan chosen when it
  was registered.
  - **The setup window** (agreed 2026-12-09): Android's screens open by themselves only in the app run
    that completed the registration, from the registration until the installation starts, and for at
    most **10 minutes**. Nothing about it is stored: any restart of the app (a crash, a power cut, the
    installation itself) closes it. Where launcher mode is on, the home app selection opens first
    (§11.3); the installation starts once the app's screen is **back in front** (Back, or Home once the
    app is the home app) and the APK is downloaded and verified. If the person leaves for the TV's own
    launcher instead, the menu comes back after 15 minutes (§11.11), when the window has closed, so no
    dialog pops up over the menu by itself.
  - **Update available**: the TV downloads it at once (no 0–10 minute wait) and installs it as above;
    Android's confirmation, where it asks, **opens by itself**, with no note or offer first.
  - **No update**: the TV reinstalls the version it runs, **once**, the same way (served by the same APK
    download), **if the server has that version** ("own version available", §10.3; agreed 2026-12-09)
    and **Android doesn't already list the app as its own installer** (the installer of record, from
    `getInstallSourceInfo`; e.g. a re-registration after a wipe on a TV that has updated itself before;
    agreed 2026-12-09). Skipping it then is a local decision, like reusing a cache: the reinstall would
    change nothing.
    It makes the app its own installer, so later updates are silent where the model allows it (whether
    it does is recorded per model in P2). The version the TV runs is served even if its plan hasn't
    released it yet (the TV runs it already). If the server doesn't have it at all (sideloaded with a
    build never uploaded), the TV skips the reinstall: the released version could be a downgrade,
    which Android refuses. The first later update that needs a confirmation then shows the note.
  - If nobody confirms (Android's dialog is cancelled), or the window closes before the installation
    starts, the normal rules apply from then on: an update installs as soon as it is verified, and one
    that needs a confirmation shows the "Update available" note. This happens after each registration:
    the first setup, and a re-registration after a wipe. Right after registration is the only time
    Android's screens open without someone pressing OK first: where launcher mode is on, the home app
    selection, then this dialog (§11.3; agreed 2026-12-08, order reversed 2026-12-09).
- While Android replaces the app, the **menu is gone for about 20 s** (seen on the sample). The stores
  switch their TVs off at night (§1.3), so a release at night (the default plans' starting schedule,
  §5.11) reaches them when they are switched on in the morning: they install within the 0–10 minute
  wait after switch-on, usually before or around opening (agreed 2026-12-09). An Admin can set any
  other time, e.g. one while the TVs are on but the store is quiet.
- Needs the one-time **"Install unknown apps"** permission.
- After installing, the app **restarts by itself** (Android's "package replaced" notification; it worked
  on the sample) and reports its new **app version**.
- **No rollback**: Android doesn't allow downgrades without uninstalling, which wipes the app's data
  (and with it the TV's key pair). A bad release is fixed by uploading a newer one.
- GUI: the TV list and detail page show the app version; the App updates page lists the uploaded
  versions and how many TVs run each; **active TVs on an outdated version for more than 7 days** after
  a newer version was released to them (counted from the later of that release and the TV joining its
  plan; agreed 2026-12-09) → Needs attention.

### 11.13 Languages
- The app is **multilingual**: **English, Russian and Kyrgyz**.
- All user-facing texts live in **translation files**, so more languages can be added without code
  changes.
- (GUI) The **admin API never sends finished text**: messages (validation errors, "changed by someone
  else", why Delete is blocked, …) are **message codes with parameters** (e.g. the names of blocking
  TVs); the GUI renders them in the chosen language.
- Each TV has a **language** setting, edited in the GUI (§12.6): **System default** (the default),
  English, Русский or Кыргызча. Many TV models don't offer Kyrgyz in their own settings, so this is the
  way to get Kyrgyz on them.
- "System default" follows the **TV's system language**; unsupported languages fall back to **English**.
- The setting is part of the **display info**: sent at registration and on every change, persisted, so
  a change shows at once and survives reboots. Before registration (registration screens) the TV uses
  its system language.
- There is no language selector in the TV app itself.
- **Translations** (GUI and TV app): Russian and Kyrgyz texts are drafted by Claude and reviewed by a
  native speaker (agreed 2026-12-04).

### 11.14 First-time TV setup (checklist)
1. Sideload the app once (USB or adb), from a copy an Admin downloaded from the app plan's page (the
   version released on the plan the TV will be on, §12.15; agreed 2026-12-09).
2. Grant **"Display over other apps"** and **"Install unknown apps"** where the TV offers their
   settings screens (§11.2).
3. Switch off the brand's own auto power-off, if it has one.
4. Make sure the TV can reach the TV port (**8443**): outbound through the store network, or through the
   company VPN, whichever the deployment uses (§3.3).
5. Open the app, note the code on the screen, and register the TV in the GUI (code check). If the TV is
   to run in **launcher mode** (§11.3), an Admin switches it on in the Register dialog (§12.8).
6. Stay at the TV. In launcher mode, the home app selection opens by itself right after registration:
   choose the app, then press Back or Home to return to it (if it was missed, or launcher mode is
   switched on later: staff screen → **Set as home app**, §11.7). Check in the GUI that the TV reports
   "home app: yes" (it shows at once, §10.7).
7. Back in the app, it installs the update (or reinstalls itself) and restarts (§11.12); confirm
   Android's dialog when it appears. Both open by themselves only within 10 minutes of registration
   (agreed 2026-12-09; before: installation first, selection after the restart).

### 11.15 App signing key
- Separate from the CA: a private key plus a **self-signed certificate** in a password-protected
  keystore, created once with about **30 years** validity.
- Used only to **sign** release APKs, by hand on the offline machine (agreed 2026-12-09): CI builds them
  unsigned and attaches a build provenance record, checked with `gh attestation verify` before signing,
  so the signed APK is exactly what CI built from the release tag (§14.1). **Never on the server,
  GitHub or the TVs.** Kept **offline**, with at least one **backup** in a separate place.
- This is the **production** key. Staging has its own key and package name, kept in GitHub's `staging`
  environment (§14.6; agreed 2026-12-09).
- **Must never change**: updates must be signed with the same key, and the Android ID depends on it.
  Android 9+ key rotation is **not** used (it's unclear whether the Android ID survives it).
- The server knows only its **fingerprint**, to check uploaded APKs.

---

## 12. Web admin GUI

### 12.1 General conventions
- **Screens**: Login, Dashboard, Franchises (with a Placeholder tab), Stores, TVs, Pending
  registrations, Image-slots, Update plans, History, App updates (Admin only).
- **App shell**: a top bar with the app name, the **language selector** and the user + role menu; a
  left sidebar with Dashboard,
  Franchises, Stores, TVs, Pending (with a count badge), Image-slots, Update plans, History, and App
  updates (Admins only).
- **List pages**: search, filters, a "show archived" toggle and a "+ New" button; rows open detail
  pages. Names sort in ICU's root collation, ignoring case and accents and following no one
  language's order (Latin before Cyrillic); the search finds names containing the text, compared as
  names are (§5.1) (agreed 2026-12-14).
- **Detail pages**: breadcrumbs; a header with the actions (Edit / Move… / Archive / Delete; a TV has
  no Move…: its store is changed under Edit, §12.6); tabs below. Archived (frozen) entities show only Un-archive / Delete (archived TVs also the maintenance
  actions of §6.2).
- **Archived rows** are greyed out and hidden unless "show archived" is on.
- **Created / Last changed** (time + user) on the detail pages of franchises, stores, slots, TVs and
  update plans,
  taken from the history log: the first entry (for TVs: `registered`) and the latest entry **made by a
  person** (automatic System entries such as renewals don't count; they stay in the History tab) about that
  entity.
- **Times** are stored in UTC and shown in the **viewer's local time zone**, formatted per the GUI
  language. This includes update plan schedules and release times, which are also **entered** in the
  viewer's local time zone, converted to UTC, and executed at that UTC moment (§3.7, agreed 2026-12-05).
- **Optimistic locking**: every entity carries a revision number. A save based on an outdated revision
  is refused: "Changed by someone else — reload to see the latest version".
- **Edits** save only the fields that changed, each with its own entry (a rename and a new
  description in one save: `renamed` and `description_changed`, one new revision). A save that
  changes nothing writes no entry and keeps the revision. A change of case alone is a rename (agreed
  2026-12-14).
- **Delete** is shown only to Admins (except on menu update plans, §12.15). It is enabled only for
  archived entities whose dependants are all archived (a tooltip explains otherwise), and for
  **expired** TVs. **Revoked** TVs have no Delete
  button.
- Related entities **link** to each other.
- **Confirmation dialogs warn about side effects**, e.g.:
  - moving a store: all its TVs' slots will be unassigned;
  - archiving a franchise that has active stores, slots or TVs;
  - archiving a store: its TVs are archived too (derived);
  - moving a slot: it will be unassigned from its TVs (derived);
  - changing a TV's store to one of another franchise, or its rotation across orientations: the slot
    will be unassigned;
  - image rollback / remove warnings (§7.3);
  - deleting an archived TV, store or franchise: archived TVs get their certificates revoked (derived).
- **Language**: **English, Russian and Kyrgyz**; all texts in translation files. See §12.14.
- **Long lists and the history** are paged on the server, 50 entries per page; history newest first.
- **Browsers**: current Chrome, Edge, Firefox and Safari.
- **Look**: Mantine's default theme; no mock-ups. **Accessibility**: usable by keyboard, labelled
  controls (Mantine's defaults); no formal standard. (All agreed 2026-12-04.)

### 12.2 Login and session screens
- **Login page**: a single **"Sign in with Microsoft"** button (Entra, own tenant); no local passwords.
  After sign-in → the Dashboard, or the originally requested page. The **language selector** is centred
  **below the button**, in the lower half of the screen (§12.14).
- **Not authorized page**, for users in neither group: shows the signed-in account, advises asking IT
  to be added to the appropriate group, and offers Sign out. The language selector is centred below
  the Sign out button, as on the login page.
- **User menu** (top right): name, role, Sign out.

### 12.3 Dashboard
- **Franchise filter** (All / one franchise) narrows everything franchise-related. Pending
  registrations, re-key requests, CA expiry and outdated app versions stay visible whatever the filter.
- **Summary cards**, each linking to its details:
  - **Pending registrations**;
  - **Offline TVs** (of all active TVs);
  - **Needs attention**;
  - **Certificates expiring ≤ 30 days**: auto-renewal (due from day 90) hasn't happened. Counts
    **active and archived** TVs, not revoked or expired ones.
- **Offline TVs** list (**active** TVs only; agreed 2026-12-08): name, store, franchise, offline
  duration, and the **last screen state** the TV reported before going offline. "Screen off" there most
  likely means switched off (the stores switch their TVs off at night, §1.3); TVs that went offline
  with the screen on (vanished while on, or unplugged) are listed **first**. The state is a hint: a
  report sent just as the Wi-Fi drops can be lost (§10.7). A TV counts as **offline after 5 minutes**
  without an SSE connection (grace period for blips).
- **Needs attention** list (offline TVs are **not** included; they have their own card and list):
  - **active** TVs with no slot, or with an archived slot;
  - slots whose TVs get a fallback size (§7.3);
  - franchises with an **active** TV that has **no slot or an archived slot** while the franchise has
    **no placeholder set** for that TV's orientation (so it shows the text fallback). Placeholders are
    optional: a franchise whose TVs all have active slots isn't flagged. ("Menu not downloaded yet"
    isn't counted: the server can't see it, and it lasts seconds);
  - active stores, slots or TVs under an **archived franchise**;
  - **archived TVs still connecting** (online now, or seen within the last 7 days): the only entry about
    non-active TVs;
  - **active** TVs whose menu has been **hidden for more than 30 minutes** ("screen off" doesn't count);
  - **active** TVs running an **outdated app version for more than 7 days** (counted from when the
    first version newer than the one the TV runs was **released to that TV**: its release on the TV's
    plan, or the TV joining that plan, whichever is later, §11.12);
  - **active** TVs whose display path setting is **automatic** but which report **normal view because
    something failed** (no usable encoder, video path failed, a picture failed to prepare): their menu is
    probably drawn below the panel's resolution (§11.7; agreed 2026-12-05). A normal view because the
    interface is already at the display size is not listed;
  - **active** TVs whose **launcher mode is on** but which report that the app **isn't the home app**:
    their menu won't come back after a standby (§11.3) (derived);
  - **active** TVs with an **update waiting for confirmation**: someone has to press OK at the TV
    (§11.12; agreed 2026-12-08);
  - **active** TVs with more than **15 minutes** of **screen-on time without a connection** in the last
    24 hours: their menu was up, but changes couldn't reach it, a network problem near the TV (§10.7;
    agreed 2026-12-08). A nightly router reboot costs a few minutes;
  - TVs with a **waiting re-key request**;
  - **CA expiry**: server TLS certificate ≤ 60 days, TV intermediate ≤ 1 year, server intermediate
    ≤ 2.5 years before expiry;
  - **Entra credential expiry** ≤ 60 days (date from the server configuration). When it passes, nobody
    can sign in to the GUI, so this must be renewed in time.
- **Recent activity**: the last ~10 history entries, with a link to the History page.
- **Live updates via AJAX**: data is fetched in the background about every 30 s and updated in place,
  without reloading the page.
- **No notifications** (no email, no Teams): the Dashboard is the only place problems are surfaced.

### 12.4 Franchises
- **List**: name, description, counts of stores / TVs / slots, status; search by name; "show archived";
  "New franchise".
- **Create / edit**: name (required), description, **menu plan** (required; the default menu plan
  preselected).
- **Detail page**: name, description, menu plan, status; tabs **Stores**, **Image-slots**,
  **Placeholder**, **History**.
- **Actions**: archive / un-archive (warns if it has active children, doesn't block); delete (Admin;
  blocked until all dependants are archived; cascades).

### 12.5 Stores
- Fields: **name and description only** (plus the franchise).
- **Global list** across all franchises, with a **franchise filter**, "show archived" and name search;
  also shown as a tab inside each franchise. Columns: name, franchise, description, TV count,
  online / offline counts, status.
- **Create / edit**: name (required), description, franchise.
- **Detail page**: name, description, franchise, status; its **TVs** with their status; **History**
  tab.
- **Actions**:
  - **move** to another franchise (warns that all its TVs' slots will be unassigned);
  - **archive** (cascades to its TVs) / **un-archive** (no cascade; picks an active franchise if its
    franchise is archived);
  - **delete** (Admin; blocked until all its TVs are archived; cascades to the TVs, revoking them).

### 12.6 TVs
- **List** columns: name, store, franchise, rotation, slot (or "No slot assigned" / "Slot archived"),
  connection (online / offline, "menu hidden", "screen off"), last seen, cert expiry, app version, app
  plan (Admins).
  - Filters: franchise, store, connection, slot state (all / assigned / no slot assigned / slot
    archived), app plan (Admins); name search.
  - "Show archived" also shows **revoked** and **expired** TVs. Inactive rows show their state:
    Archived / Revoked / Expired.
- **Detail page**, tabs **Overview** and **History**:
  - **Display**: rotation; language; slot (**Change slot** / **Unassign**); **app plan** (Admins); **display path
    setting** (automatic / normal view; Admins); **launcher mode** (on / off; Admins);
    **serving info**: size, orientation, version and a thumbnail of the image the TV currently gets.
  - **Device**: connection (+ menu visible / hidden / screen off), last seen, the **last connection
    gap** (when, how long, its cause) and the **screen-on time without a connection** in the last 24
    hours (§10.7), **resolution**, **display
    path** (video layer / normal view), **home app** (yes / no), **Android ID**,
    **device model**, app version, an **update waiting for confirmation** (its version, while one
    waits), permissions ("Display over other apps", "Install unknown apps"), cert code, cert expiry,
    registered date + user.
  - **Re-key request box** when one is waiting: code, first seen, and **Replace certificate**, disabled
    while a connection with the old certificate is open (no grace period, §9.7).
  - Description.
- **Resolution** is reported by the TV (with every re-check); it is read-only in the GUI and never set
  by users.
- **Edit** (managers and admins): name, description, store, rotation, **language**, slot (takes effect
  at once); Admins also the **app plan**, the **display path setting** and **launcher mode**.
  - **Changing the store** (§6.5): the dialog shows the slot picker, preselected with the current slot
    when the new store is in the same franchise (kept unless changed); for a store of another franchise
    the slot is unassigned and nothing is preselected (the TV shows "No menu assigned" unless a slot is
    picked) (agreed 2026-12-08).
  - **Changing rotation across orientations** (0°/180° ↔ 90°/270°) also **unassigns the slot**; within
    the same orientation the slot is kept.
  - The slot picker offers only **active slots of the TV's franchise** that match its orientation.
- The TV list offers **Set app plan** for several selected TVs at once (Admins).
- **Actions**: archive / un-archive (managers and admins); **revoke** and **delete** (Admin only).
  Archived TVs: Un-archive, Delete, Replace certificate when a re-key request waits, and (Admins)
  switching launcher mode off while it is on (§6.2). Revoked TVs:
  none (shown as "revoked" or "revoked, scheduled for deletion"). Expired TVs: Delete (Admin).

### 12.7 Orientation picker and slot picker
Used in the Register dialog and in TV edit.
- **Orientation picker**:
  - always shows a **schematic TV** (bottom bezel, lit power LED, the text "TV" on the screen), drawn
    rotated for each option; **no thumbnails**;
  - the four options sit on a **clock dial**: 0° at 12 o'clock, 90° at 3, 180° at 6, 270° at 9;
  - convention: **90° = image rotated 90° clockwise** (the image's top faces right).
- **Slot picker** (below the orientation picker):
  - shows the **thumbnail** of the selected slot's live image (the one the TV will show);
  - on an **orientation mismatch** (the TV's new orientation no longer fits the slot), the thumbnail is
    **greyed out** and a warning **under the slot picker** states the mismatch and that the slot **will
    be unassigned** on save, e.g. "Orientation mismatch: 'Burgers board' is landscape, the TV is now
    portrait (90°). The slot will be unassigned when you save."

### 12.8 Pending registrations
- **Pending tab**: code, **Android ID**, first seen, resolution, device model, Android version, network
  address. Actions **Register** and **Dismiss** (managers and admins).
- **Register dialog**: a hint to check the code on the TV's screen; name, description, store,
  orientation picker, slot picker (optional), language ("System default" preselected), app plan (Admins; the default app plan preselected; managers get the
  default without seeing the field), **display path setting** and **launcher mode** (Admins; automatic
  and off preselected; managers get the defaults without seeing the fields; agreed 2026-12-08),
  resolution (reported, read-only).
- **Dismissed tab**: code, Android ID, device model, date, dismissed by; **Un-dismiss** (Admin only).
- Re-key requests are **not** listed here (they appear on the TV's detail page), unless their old record
  was revoked, deleted or expired (§9.7).

### 12.9 Image-slots
- **List**: preview thumbnail, name, franchise, orientation, sizes present (1080 / 768 / 720), TV count,
  status. Filters: franchise, orientation; name search; "show archived"; "+ New slot".
- **Create**: franchise, name, description, orientation (with a note that it can't be changed later),
  and the **1080p image, required at creation**.
- **Detail page** (header actions Edit / Move… / Archive / Delete; tabs):
  - **Images**: one card per size (preview, dimensions, format) with Upload / Replace / **Remove**
    (Remove only for the optional 768p / 720p). Drag & drop; files that aren't JPEG / PNG or have the
    wrong size are rejected (§7.2).
  - **Versions**: the version list with thumbnails per size, date, user and **Rollback**.
  - **TVs**: the TVs the slot is assigned to: name, store, online status, and the size each TV gets.
  - **History**: the slot's history entries.
- **Fallback warning** on the list and the detail page, and **rollback / remove warnings** in the
  dialogs (§7.3).
- **Menu plan** on create and edit: the franchise's plan (shown with its name, the default) or one of
  its own.
- **Pending changes**: the list and the detail page mark a slot with a pending change; the Images and
  Versions tabs show what is live and what is pending with the time it goes live (e.g. "Pending:
  version 7, goes live Mon 06:00, plan 'Weekly'"), with **Release now** and **Discard pending**.

### 12.10 Placeholder tab (franchise detail page)
- **One row of size cards per orientation** (landscape, portrait), each like a slot's Images tab:
  Upload / Replace / Remove; Remove for 768p / 720p individually, and **Remove set** for the whole
  orientation.
- **Versions** per set with **Rollback**, also for a removed set, so it can be restored. Empty-set
  versions are listed as "Set removed" without Rollback.
- The same fallback, rollback and remove warnings as slots.
- Pending changes shown as on a slot's page, with **Release now** and **Discard pending**; they go live
  per the franchise's menu plan (the upload that creates a set, or a rollback that restores a removed
  one, while none is live: at once, §7.4).
- Read-only while the franchise is archived.

### 12.11 History
- **History tab** on every detail page; franchise and store pages have the **"include
  stores/TVs/slots"** toggle.
- **Global History page**: filters for entity type, franchise, store, action, user and date range, plus
  a name search that also finds deleted entities.
- Entries show resolved references (§8.5) and, for image changes, the thumbnail.

### 12.12 App updates (Admin only)
- Upload a new APK (checks in §11.12).
- The list of uploaded versions, with how many TVs run each, and for the newest: how many TVs it has
  been released to and when the rest get it (by app plan).

### 12.13 Labels: GUI vs TV
| Situation | GUI shows | TV shows |
|---|---|---|
| No slot assigned | "No slot assigned" | "No menu assigned" |
| Assigned slot archived | "Slot archived" | "Menu archived" |
| TV archived | "Archived" | "Display inactive" |
| Assigned, image not downloaded and prepared yet | serving info of the image it should get | "Loading menu…" |
| Another app on screen | "Online · menu hidden (another app open)" | (the other app) |
| TV in standby, network kept | "Online · screen off" | (screen off) |
| Revoked TV | "Revoked" / "revoked, scheduled for deletion" | Register button |
| Expired TV | "Expired" | registration screen with a new code |

### 12.14 Language selector
- **Languages**: English, Russian and Kyrgyz, each listed under its own name: "English", "Русский",
  "Кыргызча".
- **Fonts**: any web font the GUI uses must cover the Kyrgyz Cyrillic letters **Ң ң, Ө ө, Ү ү** (TVs
  use Android's system fonts, which do).
- **Where**:
  - **Login page**: centred **below the "Sign in with Microsoft" button**, in the lower half of the
    screen. The Not authorized page has it the same way, below Sign out.
  - **Admin panel**: in the **top bar**, next to the user menu.
- **Applied immediately**: all texts, dates and number formats switch in place, **without a page
  reload**; unsaved input in open forms and dialogs is kept.
- **Remembered per browser** (stored in the browser, not on the server), so it works before sign-in and
  survives sign-out and session expiry. Not tied to the user account.
- **Default** until a choice is made: the browser's language; unsupported languages fall back to
  **English**.
- **History content isn't translated**: names, descriptions and user names stay as recorded; action
  labels (e.g. "renamed") are shown in the chosen language.

### 12.15 Update plans
- **Two tabs**: **Menu plans** (managers and admins) and **App plans** (Admins only; hidden for
  managers).
- **List**: name, schedule, next release, how many franchises and slots have it set directly (app
  plans: TVs; slots that inherit it through their franchise are shown separately on the detail page),
  pending changes waiting for it; "+ New plan". The **default plan** of each tab is marked and has no
  Delete.
- **Create / edit**: name, description, schedule: **at once**, **one-off** (date and time; not for the
  default plans) or **recurring** (weekdays and times of day), entered in the viewer's local time zone,
  stored and executed in UTC. Editing a schedule says how many pending changes move with it, or go live at once if
  the new schedule is "at once".
- **Detail page**: the fields, the next release, what uses the plan (links), the pending changes
  waiting for it, and its **History** tab. **App plans** also show the versions released on them and
  when, **Release now** (when an upload is newer than the released version) and **Download** of the
  released version, to set up TVs with (§11.12; agreed 2026-12-09).
- **Delete** (not the default plans; menu plans: managers and admins, app plans: Admins): the dialog
  lists what uses the plan, asks for the **replacement** (the default plan preselected), and says how
  many pending changes will go live at once because of it.

---

## 13. Operations & maintenance

### 13.1 Certificates and keys
| Item | Lifetime | How it is renewed | Dashboard warning |
|---|---|---|---|
| GUI certificate (Let's Encrypt) | short | automatically by Caddy (TLS-ALPN on 443) | — |
| Server TLS certificate | 2 years | **manually**, signed with the offline server intermediate; dropped into the secrets folder; loaded without a restart. Each new one has a **later "not before"** than the one before (the CA tool refuses otherwise), and there is **no going back** to an older one: TVs that saw the newer one refuse it (§9.3). **If its key may have leaked: a new one at once** (§9.14) | ≤ 60 days before expiry |
| Server intermediate | ~5 years | offline, signed by the root; no app update needed | ≤ 2.5 years before expiry |
| TV intermediate | ~5 years | replaced ≥ 180 days before expiry; the server trusts old and new during the overlap | ≤ 1 year before expiry |
| Root CA | ~20 years | needs an app update (built into the APK) | — |
| TV certificates | 180 days | automatically by the TVs, from day 90 | card: expiring ≤ 30 days |
| App signing key | ~30 years | **never changes** | — |
| Entra client credential (secret or certificate) | secret: ≤ 2 years (Microsoft's limit) | **manually**: create a new one in Entra, put it and its expiry date into the server configuration | ≤ 60 days before expiry |

### 13.2 Backup and restore
- **Back up**: `pg_dump`, the images folder (with thumbnails and APKs) and the secrets folder; encrypt
  and restrict access (they contain the TV intermediate key).
- **Schedule**: an automated **weekly** backup (scheduled task on the host); keep the last **8 weekly**
  copies and **one per month for a year**. **Test a restore** once after setting it up and after major
  changes. Tool and destination → O12.
  - Consequence: restoring a backup up to a week old loses that week's changes. TV renewals since then
    are recovered from the certificate journal if the secrets folder survived; otherwise those TVs get
    "unknown" and must be registered again (few per week, as renewals are spread out).
- **Separately and offline**: root CA key, server intermediate key, app signing key, never together
  with the server backups.
- **After restoring the database**, the server replays the certificate journal at start-up (§3.9).
  TVs whose records are missing get "unknown" and re-register (as pending or re-key requests).
- **After restoring the secrets folder**, check that its server certificate is the newest one issued.
  If it is older (the server certificate was replaced after that backup), put the newest one back, or
  issue a new one: TVs refuse an older server certificate (§9.3).

### 13.3 Clock
- The server host's clock must be synced via **NTP** (§9.4).
- TV clocks can't be trusted: one P2 model has no clock that runs while it is unplugged and starts every
  boot on 17 September 2025 until the network sets it (2026-12-07). This is why the TV goes by server
  time only (§9.4). Its own log shows those dates for the first minutes after a boot.

### 13.4 Accepted risks
- A server clock that jumps far ahead makes TVs re-register and can leave their last known server time
  in the future; recovery = reinstalling the app (§9.4).
- A forged registration approved by mistake gets menu images and names, nothing more (§9.14).
- Restoring the database and the secrets folder from the same backup defeats the certificate journal
  (§3.9).
- Recurring plan times move by an hour in local time for viewers in a zone with daylight saving time
  (§3.7).

### 13.5 Setting up a deployment (derived outline)
1. Create the PKI offline: root CA, server intermediate (server-auth only, pathLen=0), TV intermediate
   (client-auth only, pathLen=0), and the server TLS certificate for the TV hostname.
2. Put the TV intermediate's and the TV listener's certificate and key files, named as in §3.6, into
   `/srv/online-tv-menu/secrets`; keep the root and server intermediate keys offline.
3. Create the app signing keystore (once, ~30 years) and back it up offline (production; staging's key
   is kept in GitHub, §14.6).
4. Put the TV hostname and port and the root CA certificate into the GitHub environment's variables;
   CI builds the APK with them built in (§14.1). Production APKs are then signed by hand (§11.15).
5. Register the GUI app in Entra (single tenant, platform Web, redirect address
   `https://<GUI hostname>/api/sign-in/callback`) with the app roles `MenuManager` and `Admin`, assigned to
   the two groups under Enterprise applications, with **Assignment required: No** (a user in neither
   group must still reach the Not authorized page, §4.1); put the issuer address
   `https://login.microsoftonline.com/<tenant ID>/v2.0` (with the tenant's GUID: the token issuer is
   checked against it), the client ID, the client credential and its expiry date into the server
   configuration. Each deployment gets its **own client secret** in the registration (staging's
   included): a registration holds several, each with its own expiry, deleted on its own.
6. DNS for both hostnames; publish ports 443 and 8443 only (8443 only on the VPN interface if the TVs
   use the VPN, below), besides the host's SSH port for deployment (step 7); start the three
   containers.
7. Deployment access (§14.6): a `deploy` user with the deploy script as its forced command; its key and
   the host's SSH key into the GitHub environment (`staging` or `production`).
8. If the stores reach the internet through one shared address, raise the per-address limits of the
   registration endpoint and of the time endpoint (§9.2).
9. Upload the first production APK (signed by hand, §11.15): the default app plan has released nothing
   yet, so it is released at once (§11.12). TVs are set up from a copy of it, downloaded from the app
   plan's page (§11.14).

The deploy (§14.6) updates only the containers and `deploy/`'s compose files. The **host-level parts**
(firewall, WireGuard, the backup script and timer, the `deploy` user, NTP) are set up and changed by
hand, following the setup guide in `deploy/` (agreed 2026-12-09).

**If the TVs use the company VPN** (§3.3; recommended):
- The server host joins the VPN as one more network interface. The TV listener is published **only on
  the VPN interface**; the GUI stays on the public interface (Let's Encrypt unchanged).
- The TV hostname resolves to the server's VPN address: in the stores' DNS, or through a public DNS
  record holding the private address (some routers drop such answers as DNS rebinding). Check which DNS
  servers the TVs actually ask: the P2 TVs list public resolvers (8.8.8.8, 114.114.114.114) next to
  the router, and those know only public records.
- Docker publishes a port only on an address that exists: start Docker after WireGuard, or publish the
  TV port on all interfaces and allow it only on the VPN interface in Docker's `DOCKER-USER` chain
  (Docker's port publishing bypasses host firewalls such as ufw).
- MSS clamping on the tunnels: otherwise large downloads (menu images, APKs) can stall while the small
  heartbeats still pass.
- If the stores' traffic reaches the server translated to one address, raise the per-address limits
  (step 8).

**Staging** is set up the same way, as a deployment of its own, with its own CA, hostnames and signing
key (§14.6).

---

## 14. Technology choices
Libraries, tools and conventions for the implementation, agreed on 2026-12-04. Items marked "to verify"
are checked at the start of implementation; if one fails, the named fallback is used.

### 14.1 Repository and tooling
- **One repository on GitHub, public** (agreed 2026-12-08; private until then), in the existing working
  copy. Nothing secret is in it or its history: keys, keystores, `.env` files and the secrets folder
  never are (CI checks it), and deployment details (hostnames, the root CA certificate) live in the
  GitHub environments' settings, not in the repository (§14.5):

  | Folder | Contents |
  |---|---|
  | `docs/` | This specification |
  | `api/` | **OpenAPI** definitions of the admin API and the TV API |
  | `server/` | Go server, plus the commands `cmd/ca` (offline CA tool, §14.2), `cmd/tvsim` (TV simulator, §14.7) and `cmd/devsecrets` (the development setup's throwaway secrets) |
  | `compose.yaml` (root) | The **development** setup: server and database on the developer's machine (agreed 2026-12-10); production's Compose file is in `deploy/` |
  | `web/` | React GUI |
  | `tv/` | Android TV app (Gradle project) |
  | `deploy/` | `docker-compose.yml`, Caddyfile, backup script, setup and restore notes |
  | `poc/` | Proofs of concept, not production code |

- **OpenAPI is the single source of truth** for both APIs. The Go server's types and server interface and
  the GUI's typed client are **generated** from it. The TV app's client is **written by hand** against
  the same definition (SSE, mutual TLS and conditional downloads don't suit generated clients). TV
  endpoint versioning (§10.8) is explicit in the definition.
- **Branches** (agreed 2026-12-08):
  - **`dev`**: the default branch; work is committed to it directly.
  - **`release`**: changes **only through a pull request from `dev`**. A ruleset blocks direct
    pushes, force-pushes and deletion for everyone; a pull request needs CI to pass and one approval,
    which the repository's admins may skip when merging their own (GitHub doesn't let an author approve
    their own pull request; the skip works only for merging, never for a push).
  - Workflows from outside contributors' pull requests run only after an admin approves them.
  - **Tags** (agreed 2026-12-09): a second ruleset blocks moving and deleting any tag, for everyone;
    creating one stays allowed, for the release workflow. The deploy fetches `deploy/` at a version's
    tag, so a moved tag would deploy something else.
- **CI: GitHub Actions** on GitHub's own runners builds and tests all three parts on every push to `dev`,
  every pull request to `dev` (Dependabot's and outside contributors'; agreed 2026-12-09) and every
  pull request to `release`. **No job is skipped by a filter on changed files**, so the ruleset's
  required checks always report (a check skipped that way never reports and would block the merge);
  the slow emulator and Playwright tests may still run only on pull requests to `release`, where the
  ruleset applies (§14.7). **Each new job is added to the required checks.** It also checks the repository's rules: text files stored with LF,
  nothing committed that `.gitignore` excludes.
- **Images** are pushed to **GitHub's container registry (GHCR)**, public like the repository (they hold
  no secrets: the secrets folder is mounted on the host), tagged with the commit they were built from,
  and at a release also with its version. The hosts pull them and never build.
- **Releases and deployment** (agreed 2026-12-08; two tracks agreed 2026-12-09):
  - **Two tracks.** The **system** (server, GUI and `deploy/`) is always built and deployed as one,
    under one version. The **app** (`tv/`) is never deployed by the workflow: an Admin uploads it in
    the GUI (§11.12).
  - **A release** is the merge of a pull request from `dev` to `release`. It gets the **next version
    automatically**, by date (e.g. `2026.12.8-1`, the number counting that day's releases), as a Git
    tag.
  - **The system is deployed only when it changed**: the deploy is skipped when everything changed
    since the last release lies under `tv/`, `docs/` or `poc/`, or in Markdown files. That is a list of
    what doesn't count, so a mistake in it causes an extra deploy, never a missed one. Otherwise a pull
    request to `release` (opened or updated) builds the images and **deploys them to staging**, identified by the
    commit; its merge **deploys the same images to production**, tagged with the version too.
    Production gets the images staging ran, not a rebuild (impl. §16).
  - **The app's version** is the release in which `tv/` last changed (§11.12). When `tv/` changed, a
    pull request builds the **staging APK**, signed in CI with the staging key, and the release builds
    the **production APK unsigned**, from the release tag, with a **build provenance record** (GitHub's
    artifact attestation); it is signed by hand (§11.15).
  - deploys go **over SSH** from GitHub's runner (§14.6); rollback is the same deploy, started by hand
    with an earlier version.
  - **Never released** (agreed 2026-12-09): `poc/` and the working documents (`CLAUDE.md`,
    `IMPLEMENTATION_PLAN.md`, this specification). The `release` branch holds them like every other
    file, since it changes only by merges from `dev`, but nothing released reads them: each image
    build's context admits only what that build needs (an allow-list `.dockerignore`: everything
    excluded, then the needed folders allowed back), the APK is built from `tv/` alone, the deploy
    fetches only `deploy/`, and `.gitattributes` marks them `export-ignore`, so GitHub's source archives
    of the release tags leave them out.
- **Dependabot** proposes updates for Go, npm, Gradle, Docker base images and **GitHub Actions**. Actions
  are **pinned to a commit**, not a tag (a tag can be moved, which is how a compromised action leaked
  CI secrets in 2025); Dependabot moves the pins (agreed 2026-12-09).
- **No production signing secrets on GitHub**: production's APK keystore and CA keys never go into
  GitHub. Production APKs are built unsigned by CI and signed by hand on the trusted machine that holds
  the keystore, after checking CI's provenance record (§11.15). Staging's signing key is in GitHub, in
  the `staging` environment (agreed 2026-12-09, §14.6).
- **Version numbers** (agreed 2026-12-09): one date-based numbering, but each track's number changes
  only when the track does: the system runs the version of the release it was last deployed with; the
  app is numbered by the release in which `tv/` last changed, with the version code derived from it
  (e.g. `2026120801`), so it always increases.
- The TV hostname, port and root CA certificate are not in the repository: they are variables of each
  GitHub environment, passed to the APK build (§14.5).

### 14.2 Go server
| Topic | Choice |
|---|---|
| Go | Current stable release, kept up to date through Dependabot |
| HTTP routing | Standard library `net/http` (method and path patterns); no web framework |
| API code | **oapi-codegen**: types and a server interface generated from `api/`; a missing handler fails the build. Agreed 2026-12-09 (T1.4): OpenAPI **3.1**; oapi-codegen's **strict server** on `net/http`; the generated code is committed and CI regenerates it and fails on any difference; the generator's version is pinned in `go.mod`'s `tool` directive; request and answer JSON goes through `encoding/json/v2` with unknown names refused. The **admin API's conventions** (paths without a version, JSON, the `{code, params}` error body and its status codes, revision in the body, paging, CSRF header) are written at the top of `api/admin.yaml` |
| Database access | **pgx** driver (with `pgxpool`) and **sqlc**: SQL written by hand, checked against the schema at build time, typed Go functions generated. No ORM |
| Migrations | **goose**: numbered SQL files built into the binary, applied automatically at start-up; forward only (a mistake is fixed by a new migration). **A released migration is never edited** (agreed 2026-12-09): goose remembers numbers, not contents, so an edit would silently skip production while every fresh database got it; CI checks that the migrations present at the last software release are unchanged |
| Configuration | Three sources (agreed 2026-12-09, T1.1 and T1.3), **each setting from exactly one**: (1) **environment variables** from Compose: only what Compose and the deploy set (the version, the folders' and secret files' paths, the listeners' addresses, the database URL **without** the password; a URL with one is refused); (2) **one JSON file** in the secrets folder, `server.json`, for the deployment's settings that aren't secret, read strictly with the standard library's `encoding/json/v2` (an unknown, misspelt or repeated name, a wrong type or anything after the object stops the start); (3) **one file per secret** (the database password, later the Entra client credential), named in the environment by its path (e.g. `OTM_DATABASE_PASSWORD_FILE`), Docker's own convention: no secret is in the environment (`docker inspect` shows it), and one file can be mounted into every container that needs it (the database password into `db` too). A missing version stops the start; errors quote no text from the files; secrets print and log as `[secret]` |
| Logging | Standard library `log/slog`, JSON to standard output |
| TLS | Standard library `crypto/tls`. The TV listener **accepts but doesn't require** a client certificate in the handshake; after the handshake, every endpoint except registration and time requires one and checks its fingerprint against the record (§9.2). Expired certificates and certificates not issued by a trusted TV intermediate fail the handshake; during an intermediate replacement both are trusted |
| Server certificate reload | Through TLS's per-connection certificate hook; the file in the secrets folder is reloaded when it changes, no restart |
| Signing TV certificates | Standard library `crypto/x509`; the certificate request must be EC P-256 with a valid signature |
| Offline CA tool | `server/cmd/ca`, run on the offline machine: creates the root and both intermediates (roles, pathLen=0) and signs the server TLS certificate. Also produces the test certificates (§14.7) |
| Certificate journal | Append-only file of JSON lines, flushed to disk on every write |
| SSE | Plain `net/http` with flushing; an in-memory hub maps each connected TV to its connection and certificate fingerprint (one server: no message broker). Events are sent **after the database transaction commits**. The hub closes connections on revocation, re-key and certificate expiry (timer). **Dead connections** are found by **HTTP/2 pings** (agreed 2026-12-08): a connection on which nothing has come from the TV for a while gets a ping and is closed if no answer comes in time (PoC: after 1 minute, 15 s to answer; both TVs gone at the router's nightly reboot were noticed within 30–40 s). Write deadlines alone don't notice a TV that just vanished: its small heartbeats sit in the send buffer for many minutes. Online state comes from the stream (and the re-key check, §9.7, relies on it); "last seen" is stored |
| SSE concurrency (agreed 2026-12-07) | The hub's map is guarded by a mutex. Each connection has **one writer goroutine** fed by a small buffered channel, so a slow TV never holds up an operation; a TV whose buffer is full is **disconnected** and catches up through its re-check on reconnect (events are only hints). A TV that connects while its old connection is still open **replaces** it: the old one is closed |
| Background jobs (agreed 2026-12-07) | Each job (releases, expiries, offline marking) runs as ordinary transactions under the same locking rules as users' operations; one instance of each job at a time (one server) |
| Entra sign-in | **go-oidc** and **golang.org/x/oauth2**: authorization code flow with PKCE, ID-token validation, roles from the `roles` claim. The hourly refresh is explicit, so rejected and unreachable can be told apart (§4.3) |
| Stored tokens | Sessions in PostgreSQL; refresh tokens encrypted with **AES-GCM** (standard library), key in the secrets folder (its own secret file, `OTM_TOKEN_KEY_FILE`; the Entra credential in `OTM_ENTRA_CLIENT_SECRET_FILE`). Cookies stored only as SHA-256 hashes (§4.3, agreed 2026-12-11) |
| CSRF | Per-session token in a request header (§4.4), plus Go's `http.CrossOriginProtection` as a second layer |
| Upload checks | Request size capped first (20 MB images, 200 MB APKs). Dimensions and colour model (CMYK) read from the header only, with the standard library. **EXIF rotation** and **animated PNG** are detected by a small parser of our own |
| Image files | Streamed to a temporary file while hashed (SHA-256), then renamed into place. **Files are named by UUID**; the hash is stored in the database |
| Thumbnails | Pure Go: decode, flatten transparency onto black, resize with `golang.org/x/image/draw`, save as **JPEG**. No C libraries; the server is one static binary |
| APK checks | **avast/apkparser** (package name, version code) and **avast/apkverifier** (v2/v3 signature against the configured fingerprint). **To verify** that they are maintained; fallback: Google's `apksigner` (needs Java in the image) |

### 14.3 PostgreSQL
| Topic | Choice |
|---|---|
| Version | Official `postgres` image, newest major release at implementation start, pinned: **PostgreSQL 19**, image `postgres:19` (Debian-based, not Alpine: its locale support; 2026-12-09). Minor updates through the image tag; major upgrades as a planned dump and restore |
| Name uniqueness | Every name is **normalised to NFC** on save. A **`name_key`** column holds its **full Unicode case folding**, computed in Go (`golang.org/x/text`). The same function serves uniqueness, name search and history name search |
| Scope rules | Partial unique indexes: franchises `(name_key)`; stores and slots `(franchise_id, name_key)`; TVs `(store_id, name_key) WHERE state IN ('active', 'archived')`; update plans `(kind, name_key)` |
| IDs | **UUIDv7**, generated in Go |
| Times | `timestamptz` |
| Optimistic locking | A `revision` column. The operation locks the row (`SELECT … FOR UPDATE`) and compares its revision with the one sent: another is changed by someone else, no row is not found. Each change raises it by one (2026-12-14) |
| Relations | Foreign keys between live entities; **none from the history log** (§8.5) |
| History log | One table; old and new values as JSON snapshots; indexes for the History page filters; a folded snapshot-name column for name search; a **trigger refuses UPDATE and DELETE** |
| Transactions | One operation = one transaction: the change, its cascades and all its history entries |
| Checks across rows (agreed 2026-12-07) | Optimistic locking only protects the row being saved. An operation whose rule depends on **other rows** (e.g. a slot may only be deleted while no active TV uses it; a TV may only be assigned an active slot) **locks those rows** in the same transaction (`SELECT … FOR UPDATE`, parent before children), checks, then writes. A check and its write are never in different transactions. Default isolation (read committed); unique indexes and foreign keys stay as the backstop |

### 14.4 Web GUI
| Topic | Choice |
|---|---|
| Language | **TypeScript**, strict |
| Build | **Vite**; static files served by Caddy with fallback to `index.html` |
| Components | **Mantine** (incl. its dates, dropzone and form modules) |
| API client | **openapi-typescript** and **openapi-fetch**; a middleware adds the CSRF header and turns a revision conflict into the reload message |
| Data loading | **TanStack Query** (the Dashboard's 30-second refresh is a query setting) |
| Routing | **React Router**; list filters are kept in the URL |
| Translations | **i18next** with react-i18next (Russian plural forms); dates and numbers through the browser's `Intl` in the chosen language; the choice is kept in `localStorage`; server message codes map to translation keys |
| Fonts | System font stack, no web font |
| Uploads | Dimensions and type pre-checked in the browser (the server decides); XMLHttpRequest for upload progress |
| Orientation picker | Own SVG component |
| Content-Security-Policy | Scripts from our own origin only; styles allow `'unsafe-inline'` (Mantine sets CSS variables in style attributes) |

### 14.5 Android TV app
| Topic | Choice |
|---|---|
| Language, SDK | Kotlin with coroutines; minimum API 30 (Android 11), target the latest SDK |
| UI | **Jetpack Compose** with Compose for TV (focus handling) |
| Structure | One app module. The TV's life cycle is **one explicit state machine** in plain Kotlin, testable on a PC. Dependencies wired by hand (no Hilt) |
| Concurrency (agreed 2026-12-07) | **One owner of the state**: a single coroutine (actor) handles every input in order: SSE events, re-check answers, finished downloads and preparations, timers, screen on/off, the staff screen's actions. Slow work (network, files, Keystore, encoding) runs on other dispatchers and reports back as a message to it; the main thread only draws (§11.1). **A newer instruction cancels an older one**: e.g. a new image cancels the preparation of the previous one still running. The screen swaps only to a fully prepared picture, on the main thread |
| HTTP | **OkHttp**; hand-written client; **kotlinx.serialization** |
| SSE | OkHttp's SSE add-on; reconnect, backoff, jitter and heartbeat timeout are our own code |
| Persisted state | **DataStore** for display info, assignment state, flags, last known server time, the newest server certificate date (§9.3) and the pending request; images, prepared pictures and the APK as files in internal storage. **Every write is atomic** (agreed 2026-12-07): files are written under a temporary name and renamed into place (DataStore does the same), so a crash or power cut leaves the old state or the new one, never a mix. `allowBackup=false` plus extraction rules that exclude everything |
| Image display | Android's own image decoder (no Glide or Coil) draws the picture (rotation, fit with black bars, transparency on black, scaling) into a bitmap at the display size; **MediaCodec** encodes it as a short H.264 clip, saved to a file, and decodes it onto a **SurfaceView** (the hardware video plane), reusing the decoder for a flash-free switch. Normal view instead (the bitmap at the interface's size) where the interface already runs at the display size, and as the fallback (§11.7) |
| Keys | Android Keystore, EC P-256, signing only, no validity dates; the issued certificate is stored with the key |
| Certificate request | **Bouncy Castle** PKCS#10 builder, signed by the Keystore key |
| Client certificate | A small key manager that hands OkHttp the Keystore key and certificate |
| Server check | A **custom trust manager** implementing §9.3: signatures up to the built-in root, exactly three certificates, the server-intermediate role, **expiry only** against the last known server time, no server certificate older than the newest one accepted; normal hostname check |
| Foreground service | Type "special use" with the required permission and subtype; started on boot. **To verify** that Android 15's limits on starting foreground services from boot don't cover this type |
| Screen on/off | Screen-on/off broadcasts registered in the service, plus the activity's visibility |
| App update | Android's **PackageInstaller** sessions marked "no user action required" (silent on Android 12+); where Android insists, OK on the remote opens the system confirmation (§11.12). Before installing, the APK's hash and **package name** are checked: only its own is installed (§9.14) |
| Builds per deployment | TV hostname, port and root CA certificate come from the **GitHub environment's variables** (agreed 2026-12-09), passed to the build; the build date is built in as the initial last known server time. The package name is fixed per deployment: production's never changes; **staging** builds have their own, the label "Online TV Menu STAGING" and the on-screen marker (§11.7) |

### 14.6 Deployment
| Container | Image | Health check |
|---|---|---|
| `server` | Two-stage build: static Go binary on **distroless**, running as non-root | The binary's own `healthcheck` subcommand calls its local health endpoint |
| `frontend` | Two-stage build: Node builds the GUI, copied into the **official Caddy image** with our Caddyfile | `wget` to a local path |
| `db` | Official `postgres` image, pinned major version | `pg_isready`; the server starts only once the database is healthy |

- All containers: `restart: unless-stopped` and the shared log settings (10 × 50 MB), defined once in the
  Compose file.
- **Server image** (agreed 2026-12-10, T1.5): built from `server/` with an allow-list `.dockerignore`
  (no tests, no development command); `golang` build stage, `gcr.io/distroless/static-debian13:nonroot`
  (uid 65532) to run; base images pinned **by digest**, moved by Dependabot. The health check is in the
  image (`HEALTHCHECK`, the `healthcheck` subcommand), so every Compose file gets it.
- **Database password file**: one file, given to both containers as a Compose secret (mounted at
  `/run/secrets/db_password`): `OTM_DATABASE_PASSWORD_FILE` for the server, `POSTGRES_PASSWORD_FILE`
  for `db`, which reads it only when it creates its data folder. The file can belong to the server's
  user with mode 600: the database image reads it as root before dropping to its own user (checked on
  a Linux engine, 2026-12-10). Where it lies on the host is settled with production's Compose file
  (T12).
- **Development setup** (agreed 2026-12-10): `compose.yaml` at the repository root, with `server`
  (built from source, version `dev`) and `db`; `go -C server run ./cmd/devsecrets` first writes
  throwaway secrets into `dev/` (ignored by Git): a test TV listener chain valid for a year,
  `server.json` with `{}`, a random database password. The admin listener is published on
  `127.0.0.1:8080` only.
- **Caddy's data** (Let's Encrypt certificates and account) is kept in a bind mount (§3.6), so recreating
  the container doesn't request new certificates and run into Let's Encrypt's rate limits.
- **Secrets folder**: owned by the server's non-root user, mode 700, mounted only into `server`; not
  read-only, because the server appends to the certificate journal.
- **Updating** (agreed 2026-12-08 and 2026-12-09; §14.1 for when): the workflow connects to the host
  over **SSH** with that environment's key and runs the **deploy script**. It accepts nothing but a
  **version or a commit ID** (staging deploys pull requests, which have no version yet), and:
  - fetches `deploy/` at that commit from the public repository, so a changed compose file reaches the
    host with the deploy;
  - sets the image tag and the version the server reports in `.env`: the server reads its version from
    the environment, not from its build, so production can run the images staging ran;
  - runs `docker compose pull` and `docker compose up -d`, and waits until the server's health endpoint
    reports that version. Migrations run at server start.
  - On the host the key may run **only the deploy script** (a forced command in `authorized_keys`, no
    shell, no forwarding), for a separate `deploy` user.
  - Each key and the host's own SSH key (pinned, so the runner can't be led to another host) are kept as
    secrets of a GitHub **environment**: `staging` and `production`. GitHub gives no secrets to pull
    requests from forks, so only the repository's own pull requests deploy. The `production`
    environment accepts only the `release` branch, so a workflow changed in a pull request can't reach
    its secrets (agreed 2026-12-09).
  - The host's SSH port must be reachable from GitHub's runners, whose addresses change: in practice
    from the internet (key-only sign-in). On-premise behind NAT this needs a port forward.
- **Host**: Linux with Docker Engine and the Compose plugin; NTP through chrony or systemd-timesyncd
  (§13.3); the firewall allows only 443, 8443 and SSH (8443 only from the VPN if the TVs use it, §13.5).
- **Staging** (agreed 2026-12-09): a deployment of its own, set up like production (§13.5):
  - its own host, GUI and TV hostnames, and deploy key;
  - its own **private CA** (root, server intermediate, TV intermediate, server certificate). Its root and
    server intermediate keys are kept on the developer's own machine, never on GitHub or the staging
    host: they protect only test TVs, so the offline ceremony isn't needed, but the staging server
    mustn't be able to leak them;
  - its own **APK signing key**, in the `staging` environment, and its own **package name**, so neither
    server accepts the other's APKs and a staging app can never replace the production one (§9.14).
    Staging builds are labelled "Online TV Menu STAGING" and show a marker on screen (§11.7);
  - sign-in through the **same Entra registration**, with one more redirect address and **its own
    client secret** (agreed 2026-12-09): a leak is fixed by deleting it, without touching production's;
  - **test data only**, never a copy of production (it would hold the TV intermediate key and staff
    names). The data is **disposable**: when a pull request's migration changes after staging applied
    it, staging's database is reset (setup guide; agreed 2026-12-09);
  - **test TVs only**. A test TV that moves to production use gets the staging app uninstalled first,
    or better, a factory reset.
- **Backup tool and destination**: open → O12.

### 14.7 Testing
| Part | Level | Choice |
|---|---|---|
| Server | Unit | Standard `testing`: name folding (ß, Cyrillic, Ң/Ө/Ү, NFC), crafted upload files, size classes, codes, certificate requests, journal replay |
| Server | Database | **Real PostgreSQL** through **testcontainers-go**, migrations applied: cascades, unique indexes, optimistic locking, the history trigger. The database is never mocked |
| Server | Spec as tests | The per-operation reference (§6.7: history entries and SSE events) becomes **table-driven tests**, one row per operation |
| Server | Time | An injectable clock and Go's `testing/synctest`: expiry, renewal from day 90, request expiry, the offline rule, connection-gap causes, heartbeats, and update plan releases (recurring and one-off; catching up after an outage: a one-off plan whose time passed while the server was down fires once at start-up, missed recurring times count as one) run in milliseconds |
| Server | Sign-in | A small fake OpenID provider; only the issuer address in the configuration differs, no test-only code path |
| All | TV simulator | **`tvsim`** (Go) speaks the real TV protocol (key, registration, SSE, re-check, conditional downloads, reports). Used for GUI development and demos without TVs, **load tests** (~300 TVs, reconnect after a server restart) and protocol checks (it shares only the API definition with the server) |
| TV app | Unit (PC) | The state machine (every start-up row of §11.5), backoff and jitter, the install check (hash, own package name only), and the **trust manager** against test certificates from the CA tool (valid, wrong role, four certificates, expired, "not before" in the future = must pass, older than the newest accepted = must fail, also after a wipe) |
| TV app | Emulator (CI) | Keystore key generation, certificate request, mutual TLS against a test server; Android TV emulators at API 30 and the latest API |
| TV app | Real TVs | A **manual checklist per release** on the TV models in use: start on boot, standby and wake, the 15-minute return, update install, permissions, the brand's auto power-off, the display path (video layer at the panel's resolution, preparation time, flash-free switch, the picture shown at once after a restart), whether standby stops the app, launcher mode (the menu back after a wake, the Home key, the home app selection opening by itself right after registration, then the installation once back in the app, nothing opening by itself after 10 minutes or an app restart), the staff screen (long press of OK, its pending actions after a dismissed dialog, upright with matching arrow keys on a rotated TV, "home app: yes" in the GUI right after Set as home app), reconnecting when the network returns |
| GUI | Components | **Vitest** with React Testing Library: orientation picker, slot-picker mismatch warning, delete-button rules, message codes |
| GUI | End to end | **Playwright** against the full stack in Docker Compose, with the fake sign-in provider and `tvsim` as TVs |
| GUI, TV app | Translations | CI checks that every key and every server message code exists in English, Russian and Kyrgyz |

- On GitHub Actions, whenever CI runs (§14.1): unit and database tests every time; emulator and
  Playwright tests on pull requests to `release`.

---

## 15. Decision log: superseded and rejected alternatives

### 15.1 Superseded decisions
Earlier decisions or proposals that were replaced. Only the "Final" column is valid.

| Topic | Earlier | Final |
|---|---|---|
| Image rotation | Server rotated images before sending | TV rotates; the server serves images as uploaded |
| Slot orientation | Slots had no orientation; later, orientation changes were tracked in the version register | Orientation locked at slot creation |
| Image sizes | Full HD required, HD optional | 1080p required; 768p and 720p optional |
| TV certificate lifetime | 90 days, renewal from 30 days before expiry | 180 days, renewal from day 90 |
| Roles | One role | Menu manager and Admin, through Entra groups |
| History | Only image changes were logged | Unified log of all changes; images also have a separate version register |
| TV moved to another store | User must re-pick a slot; then: slot unassigned by default, the dialog may offer picking a new one | The dialog always shows the slot picker: within the same franchise the current slot is preselected and kept; for another franchise's store it is unassigned, nothing preselected (2026-12-08) |
| Renewal trigger | Server announces that renewal is due | The TV tracks renewal itself, using server time |
| Expired certificates | Server answers "expired" | Rejected in the handshake; the TV judges expiry by server time |
| Android ID on the TV | Shown in the diagnostic overlay | Only on the registration screen (and in the GUI) |
| TV status texts | "No image assigned" / "Image archived" | "No menu assigned" / "Menu archived" |
| Dashboard certificate warning | ≤ 14 days | ≤ 30 days |
| Dismissed devices | Device model not stored | Android ID and device model stored |
| Orientation picker | Slot thumbnail on the schematic TV | Schematic TV only; thumbnail in the slot picker |
| Archiving an assigned slot | Briefly: clear the assignment | Undone: the assignment is kept; the TV shows "Menu archived" |
| Return to the menu | After N minutes without remote input | 15-minute timer from when the menu left the screen (background apps can't see remote input) |
| Re-key refresh | Device model and Android version | Device model and resolution |
| Registration code | Prefix of the certificate fingerprint | Prefix of the public-key fingerprint (no certificate exists yet) |
| TV's check of the server certificate | Validity dates ("not before" and "not after") against the last known server time | Only "not after"; "not before" ignored, since the lagging time would lock TVs out after a server certificate renewal |
| A leaked server TLS key | O17 open: a copy would pass the TV's checks until the certificate expires (≤ 2 years) | The TV refuses a server certificate older than the newest it has accepted (compared with each other, never with a clock); after a leak, a new certificate at once (2026-12-08) |
| How the TVs reach the server | O15 open: the public TV port or the company VPN, to be decided before M9 | Not a design question: the app, the server and the certificates are the same either way, only DNS and the host's network set-up differ; chosen at deployment (§13.5), the VPN recommended (2026-12-08) |
| "Placeholder changed" on the TV | Drop the cached placeholder, then fetch the new one; later (O9) also TV-side drops on franchise move / orientation change, detected from display info | Keep showing it until the replacement is complete; drop only on the server's signal (unassigned, archived, "none"). The TV deduces nothing from names or rotations |
| Dashboard: missing placeholder | Franchise has TVs of an orientation without a set | Only while an active TV has no slot or an archived slot and there is no set for its orientation |
| GUI language | Follows the browser's language; English and Russian | Selectable on the login page and in the top bar, applied immediately, remembered per browser; browser language is the default. Kyrgyz added (GUI and TV app) |
| TV app language | Follows the TV's system language only | Per-TV language setting in the GUI ("System default" keeps the old behaviour), sent with the display info |
| TV image identity in the protocol | Version numbers | SHA-256 hash of the exact file, checked by conditional download (TV sends its hash; "not modified" or the new file) — versions are per slot and can coincide |
| Created / updated | Fields on slots only | "Created" and "Last changed" on all detail pages, read from the history log |
| TV resolution reporting | Physical panel resolution, reported at registration (and re-key) only; later the resolution the app can draw at | The resolution the TV displays menus at (through the video layer: the panel's), sent with every re-check; the server compares (2026-12-05) |
| Drawing the menu on the TV | The image drawn in a normal view, at the resolution the interface runs at (720p on the sample) | Prepared once per image and setting, encoded on the TV as a one-frame video and shown through the hardware video decoder at the panel's resolution; normal view only as a fallback (2026-12-05, after PoC P5), and where the interface already runs at the display size: there the TV prepares nothing (2026-12-05, after the second TV model; the TV decides, reporting the reason) |
| Permissions reporting | With the re-check and whenever they change | With every re-check; the TV stores and compares nothing |
| Home-launcher role | Rejected together with the kiosk lock (§15.2; the launcher part retired from there 2026-12-07): Home and the OEM settings must stay reachable | **Launcher mode**, optional per TV, set by Admins, default off (2026-12-07, after P2): the P2 firmwares force-stop every app but the home app in standby, so only the home app's menu returns after a wake. The Home key still opens the TV's own launcher there, so the reason for the rejection no longer applies (§11.3) |
| Reconnecting after a network outage | Only the backoff (§10.5): a TV whose network returned during a wait of up to 60 s waited it out | When the network comes back, a waiting connection retries within its own network-back window (≈ 0–10 s), independent of the backoff (2026-12-07) |
| Thumbnails | History thumbnails only | One per uploaded file, made at upload; used for history entries and as GUI previews |
| Menu scheduling | Rejected: one fixed set per slot, changed by hand; then briefly (O13) a scheduled time per change | **Menu update plans** (2026-12-05): franchises must have one (the default menu plan, "at once" to begin with), slots may; TVs have none (their slot changes take effect at once); changes go live at the plan's time, held on the server (§5.11, §6.8) |
| Installing app updates | "Update available" note; Android's dialog only when someone presses OK; then briefly (O14) a nightly install window opened by the server, with the APK downloaded ahead | Installed automatically as soon as downloaded and verified; released to each TV at once or at its **app update plan's** time, nothing ahead (2026-12-05). Silent on Android 12+ once the app installed the version it replaces (seen on the sample in P1); the note and OK remain only where Android insists on a confirmation |
| Changes without a plan | Instant (2026-12-05, first proposal) | Franchises always have a menu plan; "at once" is a schedule like any other |
| Default plans' starting schedule | At once (2026-12-05) | Every day at 21:00 UTC (03:00 in Bishkek), both kinds; Admins change it as needed (2026-12-09) |
| Releasing an app version at once | Never: a version waited for its plan's time (2026-12-05) | Release now on an app plan (Admins), and an upload while a plan has released nothing yet (2026-12-09) |
| The app sideloaded at setup | Any copy of the APK | A copy an Admin downloads from the app plan's page: the version released on it, which the server always has (2026-12-09) |
| App plans on TVs | Optional; without one, updates at once (2026-12-05) | Required, with a default app plan that works like the default menu plan (same day) |
| Plan times | Entered and run in the deployment's time zone | Entered in the viewer's local time zone, stored in UTC, executed at that UTC moment, shown in each viewer's local time zone; no deployment time zone (2026-12-05) |
| Release times and the network maintenance | Release times had to avoid the stores' nightly network reboot (about 04:00) | No rule in the spec: users are asked verbally to avoid the maintenance time (which may shift); the design must hold up in an unstable network anyway, a hard requirement (§1.4, 2026-12-05) |
| The first update after sideloading | Confirmed through the "Update available" note whenever the first update came; a self-reinstall during setup was to be checked in P2 | **Installed right after registration**, while someone is at the TV: the available update, downloaded at once, or else a one-time reinstall; Android's dialog opens by itself (§11.12, 2026-12-05). An on-screen offer with OK first was considered and dropped: two presses instead of one |
| A TV's menu plan | Required on every TV (default menu plan); governed the TV's slot changes, held as a pending slot change, with discard rules, a check at release and exceptions for TVs without a slot | **No menu plans on TVs**: every slot change on a TV takes effect at once. The slot's own plan covers rollouts (2026-12-05) |
| Re-check: app version | The latest app version; the TV compares it with its own | "Update available: yes / no"; the server compares with the version the TV reports (2026-12-05) |
| Confirmations at the TV | No screen of its own: only the "Update available" note, and OK opens Android's dialog | A **staff screen** behind a long press of OK (§11.7): the pending actions (Install update, Set as home app), a read-only status, the TV's settings. A note per pending action stays. Considered and dropped: notes only, with no screen (nothing to check the TV with locally); opening it with a short OK (a stray press would open it) (2026-12-07) |
| Plan lifecycle | Active ⇄ archived → deleted, like other entities (2026-12-05) | No archiving: a plan exists or is deleted; deleting one in use moves its users to a replacement; one-off plans are deleted after running (same day) |
| A TV's app plan changed | No event: the TV learned of versions already released on its new plan at its next reconnect | "App update available" whenever an operation changes the latest version released to a TV (plan change, deletion with a replacement, schedule edited to "at once") (2026-12-08) |
| Download jitter | 0–60 s only after "image changed" and "placeholder changed"; the downloads after a reconnect's re-check at once | 0–60 s before every download that follows a re-check while a picture is on screen, so reconnecting crowds spread out too; at once with nothing to show, and after "assignment changed" or "TV un-archived" (2026-12-08) |
| Reports between reconnects | Only with the re-checks on reconnect and after events; optionally on Android's display-change notice | Also an extra re-check when the app's screen comes back to the front, after its own display path switch, when an update starts waiting, and on a display change (2026-12-08) |
| Screen-state reports | Only when Android signals a change; a report lost as the Wi-Fi dropped in standby stayed lost | Also with every re-check, with the time since boot, since the app started and since the last screen change; the server works out every connection gap's cause and the screen-on time without a connection (2026-12-08) |
| A placeholder set's first image | Went live per the franchise's menu plan, like every placeholder change; then (2026-12-08) at once only for the upload that creates a set | At once whenever a change brings a set back while no set of that orientation is live: the creating upload, or a rollback restoring a removed set, like a new slot's first image (2026-12-08, spec review) |
| App release times | Set outside opening hours, to keep the 20 s without a menu away from customers; then (2026-12-08) while the TVs are on but the store is quiet | The TVs are switched off at night; a nightly release (the default plans' start) installs at the morning switch-on, within 10 minutes, usually before or around opening (2026-12-09) |
| Dashboard offline list | All offline TVs: name, store, franchise, offline duration | Active TVs only, with the last screen state reported before going offline; those that went offline with the screen on listed first (2026-12-08) |
| Archived TVs | Frozen, with Replace certificate as the only exception | Switching launcher mode off is a second exception, so the Admins' fallback always works (2026-12-08) |
| A leaked TV intermediate | Replace it; the TVs re-register | No emergency: replaced with the normal overlap, since its certificates are never on record and it can't pose as the server; distrusting it at once would cut off every TV (2026-12-08) |
| Repository | Private on GitHub; direct commits to `main`, no branch protection | Public; `dev` for direct commits, `release` only through pull requests, enforced by a ruleset (2026-12-08) |
| Releases and deployment | A release tag pushed by hand; on the host, set the version and pull by hand; then (2026-12-08) every release built and deployed everything under one version | Two tracks (2026-12-09): the **system** (server, GUI, `deploy/`) is deployed as one, only when it changed: a pull request to `release` deploys it to staging, its merge (the next date-based version, automatically) to production; the **app** is never deployed, an Admin uploads it. Deploys over SSH to a forced deploy script that takes a version or commit ID and fetches `deploy/` at that commit (2026-12-08, 2026-12-09) |
| Version numbers | Separate numbers for server and app, yet the APK's version code from the repository's release tag (a contradiction found in the spec review of 2026-12-08) | One date-based numbering; each track's number changes only when the track does; the app's is the release in which `tv/` last changed (2026-12-09) |
| Production APKs | Built and signed by hand from a deployment file outside the repository | CI builds them unsigned from the release tag, with the deployment values from the GitHub environment, and a build provenance record; signed by hand after checking it (2026-12-09) |
| Staging | Not planned (plan Q3: no staging host); then (2026-12-08) named in the release flow without a definition | A deployment of its own: own host, hostnames, CA, signing key (in GitHub) and package name, a STAGING marker, the same Entra registration, test data and test TVs only (2026-12-09) |
| CI triggers | Pushes to `dev` and pull requests to `release` | Also pull requests to `dev` (Dependabot, outside contributors); no job skipped by filters on changed files; `production` accepts only the `release` branch; actions pinned to commits; tags can't be moved or deleted (2026-12-09) |
| What an app plan has released | Worked out from its schedule and the upload times | Recorded per plan as it happens; a new plan starts where the default app plan is; every release logged (2026-12-09) |
| Reinstall right after registration | The TV reinstalls the version it runs, served by the APK download (which serves the released version) | Only if the server has the TV's own version, which it then serves; otherwise skipped (2026-12-09) |
| Choosing the app as home app | O16 open: (a) a setup step only, or (b) the app asking whenever its screen is shown; then, earlier on 2026-12-08: never asked by itself | The home app selection opens by itself once, right after registration, when launcher mode is on; otherwise only through the staff screen's Set as home app (2026-12-08) |
| Order of the setup screens after registration | The installation (update or reinstall) first, then, after its restart, the home app selection (2026-12-08); that needed a stored marker to survive the restart | The home app selection first, then the installation once the app's screen is back in front, both in one app run within a **10-minute setup window**; nothing stored. The reinstall is skipped when Android already lists the app as its own installer (2026-12-09) |
| Optimistic locking | `UPDATE … WHERE id = $1 AND revision = $2`, zero rows = changed by someone else | Lock the row, then compare its revision: tells a changed entity from a deleted one, checks its state before writing, and is the lock the checks across rows need anyway (§14.3; 2026-12-14) |
| Users table | None: Entra owns the users; sessions kept the display name (2026-12-11) | A table of the users seen at sign-in and refresh, which sessions refer to, for current names in history (§5.12, §8.5; 2026-12-12) |

### 15.2 Rejected alternatives
Don't propose these again without a new reason.

| Alternative | Why it was rejected |
|---|---|
| The server converting each upload into a one-frame video for the TVs | The TVs encode themselves, according to their capabilities (display size, encoder, fallback), once per image; the server keeps serving images as uploaded (2026-12-05) |
| A "UI resolution" setting on the TV instead of the video layer | Not present on the sample; can't be relied on (2026-12-05) |
| Per-entity history tables; tombstones to keep foreign keys | One unified log with snapshot references, no foreign keys, ids resolved at read time |
| Snapshot fields on the TV record, or a separate revocation table, for revoked TVs whose store was deleted | A nullable store reference is enough |
| Pinning the server intermediate's key in the APK | Every rotation would need an app update; the TV checks the role instead |
| A revocation list (CRL) on the TV | The server checks every certificate against its records |
| Device owner mode | Needs a factory reset and adb per TV. It would have given silent updates, but those turned out possible without it on Android 12+ (P1) |
| Kiosk lock | Home and the OEM settings must stay reachable |
| After a leaked TV intermediate: the server telling connected TVs to renew at once, then dropping the old intermediate early | Breaks "the server doesn't announce renewal" (§9.10) and cuts off every TV offline at the cut-off, for no security gain over the normal overlap (§9.1, 2026-12-08) |
| Deploying through a self-hosted GitHub runner on the hosts | In a public repository, a fork's pull request can change the workflow to run on that runner, which has Docker (root) on the host; one mistaken approval would hand it over (2026-12-08) |
| Hosts pulling their own updates (a timer watching a channel tag) | Safe and needs no inbound access, but SSH was preferred for the deploy log in GitHub and no delay (2026-12-08) |
| Staying private with GitHub Pro (for the ruleset) | Going public costs nothing, also gives free CI minutes, and nothing secret is in the repository (2026-12-08) |
| Image tags from each part's file contents, deploying server and GUI separately | A missed input in the hand-kept lists means a change silently isn't deployed; server and GUI could drift apart; the health check and rollback get complicated. The two-track release keeps them together (2026-12-09) |
| Byte-identical builds, so an unchanged image changes nothing on the host | Depends on reproducible Docker builds (timestamps); when that breaks, nobody notices (2026-12-09) |
| A separate release track per part (server, GUI, app) | Three workflows and a compatibility record between server and GUI versions (2026-12-09) |
| Signing production APKs in CI with the key in GitHub | The key can never be replaced: a leak means reinstalling and re-registering every TV by hand, and with GUI admin access or the server TLS key someone could run their own code on every TV. CI runs much third-party code. It would save one command, since the upload stays manual (2026-12-09) |
| Signing production APKs through a cloud key vault (key imported into Azure Key Vault's HSM, CI signing through it) | The key can't be copied out, but the workflow can still get any APK signed, which can never be revoked; a second copy of the key; cost and set-up. Only worth it if app releases become frequent (2026-12-09) |
| A leaked server TLS key: accepting the risk (O17 a) | A copy would pass the TVs' checks for up to 2 years; the check on the TV is small (§9.3, 2026-12-08) |
| A leaked server TLS key: a shorter server certificate lifetime (O17 c) | Only shrinks the window, at the price of a manual ceremony with the offline intermediate every few months (2026-12-08) |
| Holding or cancelling an app version that waits for its release | A newer upload overtakes it; enough at this scale (§11.12, 2026-12-08) |
| Keeping `poc/` out of the `release` branch (release pull requests from a generated branch: `dev` minus `poc/`) | It needs a CI check that the extra commit only deletes `poc/`, a local script (a pull request opened with a workflow's own token starts no workflows, so the required check would never report), a refresh before every merge and merge commits only; the PoC commits would stay in `release`'s history anyway. Nothing released reads `poc/` (2026-12-09) |
| A pilot app plan out of the box (a few TVs updated first) | Testing happens on staging; Admins set up plans by hand when needed (2026-12-09) |
| A "Download the app" button on the Pending registrations page | Clutter, and a TV only appears there once it already runs the app; an Admin gives the setup person a copy instead (2026-12-09) |
| The app asking Android for the home role by itself (O16 option b: whenever its screen is shown, until chosen) | A system dialog would pop up over the menu in front of customers, often when nobody is at the TV to answer it; the staff screen's Set as home app, the "Setup unfinished" note and Needs attention instead. The selection opens by itself only once, right after registration, when someone is at the TV (§11.3, 2026-12-08) |
| RFC 9457 "problem details" as the admin API's error body | Built around `title` and `detail` in finished English text, which the admin API never sends; without them only a URI standing in for the code is left. Our own `{code, params}` body instead (2026-12-09) |
| The revision in HTTP's `ETag` / `If-Match` headers | A list answer can't give each row its own ETag, and generated clients handle headers per call; the revision is a field of the entity and of the change instead, a conflict is 409 (2026-12-09) |
| One paging scheme for lists and history | Positions everywhere lose "page 2 of 6" on entity lists; page numbers on the history shift while new entries arrive, and its total grows slower. Page numbers for lists, a position for the history (2026-12-09) |
| `SERIALIZABLE` isolation with automatic retry, for checks across rows | Simpler to reason about, but conflicts surface as retries under load; explicit row locks instead (§14.3, 2026-12-07) |
| Automatically revoking the old record when the same Android ID registers again | A forged request plus a careless approval would knock out a real TV |
| Refusing such requests with a message on the TV | Nothing may happen on the TV: neutral re-key flow instead |
| A GUI link between records that share an Android ID | Clutter |
| Needs attention entries for missing permissions or device owner | Not needed |
| Hardware key attestation | Support varies on TVs; the human code check is the defence |
| Retention limits, purging old versions | Whole-set versions share files (would need reference counting) |
| Email / Teams notifications | The Dashboard is the only place |
| Minimum app version / emergency brake | Backward compatibility instead |
| Port 80 for Let's Encrypt | TLS-ALPN on 443 |
| SNI passthrough or a second IP address for the TV API | Separate port 8443 |
| Accepting expired certificates in the handshake just to answer "expired" | The TV judges expiry itself |
| A TV-side safeguard against server clock jumps | Accepted risk, given NTP |
| Android 9+ APK key rotation | Unclear whether the Android ID survives it |
| Safety-net polling | SSE plus the re-check on every connect cover it |
| Server-side rotation or resizing for TVs | The TV rotates and scales; the server serves files as uploaded |
| A separate time endpoint with a Let's Encrypt certificate | Doesn't fix the clock problem (its dates would be checked against the TV's clock or the lagging time); Let's Encrypt validation needs port 443; old TVs' root stores drift. Ignoring "not before" fixes it instead |
| Backdating "not before" on server certificates and intermediates | Fragile, easy to forget |
| One rollback history entry per changed size | Clutters the log; one entry with the restored 1080p thumbnail |
| Image hashes in the re-check response | Conditional download instead: one request, no race with an upload |
| Rejecting PNGs with transparency | Accepted; transparent areas shown as black |
| A "restart the app on the TV" note in the Un-dismiss confirmation | Not wanted |
| TV-side detection of franchise moves / orientation changes to drop images early | The server decides; a franchise rename would have looked like a move |
| Ending the session when Microsoft can't be reached | Only a rejected refresh ends it; an outage would sign everyone out |
| Daily backups | Weekly is enough; menus change rarely |
| Rejecting APKs whose minimum Android version is above 11 | Not needed |
| A 10-character registration code | 8 characters suffice, given physical presence and the 7-day window |
| TV plans governing a slot's image changes | The same slot would be at different versions on different TVs |
| Scheduling a TV's slot changes (a TV menu plan, also inherited through store or franchise) | Little gain: replacing the images of the slot the TVs show, under the slot's plan, covers rollouts. Lost: switching only some of a slot's TVs to another slot at a set time. Removed with it: pending slot changes, their discard rules and the exceptions (2026-12-05) |
| Pushing or downloading scheduled changes ahead of time (menus and app updates) | The TVs know nothing of plans; the server sends the usual notifications when a change goes live |
| A TV that missed its app release (offline) waiting for its plan's next release time | Kept simple: the release is a state on the server; a TV that reconnects gets "update available: yes" and updates, whatever the time |
| Refusing to delete a plan while it is in use | Up to 300 TVs would have to be reassigned by hand first; a replacement in the delete dialog instead |
| A slot overriding its franchise with "no plan, instant" | Plans are required; "at once" is a schedule like any other |
| Several repositories (server, GUI, TV app) | One repository: changes often span parts; the spec sits beside the code |
| A Go web framework; an ORM | Standard `net/http` and hand-written SQL checked by sqlc |
| Stateless sessions: a signed token of our own (or Microsoft's JWT) in the browser instead of a session row | A session must end at once (sign-out, a rejected refresh, a user without roles), which a token valid until its expiry can't do without a list of ended sessions, a table again; the role changes during a session; the refresh token needs server-side storage (inside the cookie, each old copy would stay a session of its own, and only an active browser would be re-checked). A token in the browser's JavaScript could also be stolen by script. Its gain, no lookup per request, is noise at this scale with one server (2026-12-11) |
| The sign-in attempt in an encrypted cookie instead of a table | No table, but a replayed callback within its 10 minutes couldn't be refused, and the token key would serve two purposes (2026-12-11) |
| Refreshing tokens during a request when due | Adds up to the token endpoint's timeout to that request, two requests could refresh one token at once, and idle sessions would never be checked; a background job instead (2026-12-11) |
| Signing out of Microsoft too | Staff use the same account for mail and Teams; sign-out ends this app's session only, and the account picker at sign-in lets another user sign in (2026-12-11) |
| Microsoft's MSAL library for sign-in | Its cache is in memory only (we would still store and encrypt its blob), it refreshes silently (the hourly role re-check needs an explicit refresh) and hides rejected vs unreachable; go-oidc + oauth2 instead |
| An ICU case-insensitive collation, or Postgres `casefold()`, for unique names | A folding key computed in Go: one function for uniqueness and search, independent of the database's ICU version |
| Naming image files by their hash | Files would be shared between slots, complicating deletion; UUID names, hash in the database |
| Fluent UI, MUI or shadcn/ui for the GUI | Mantine covers the needed components, incl. dates and a dropzone |
| A web font for the GUI | System font stack; covers Ң, Ө, Ү on Windows and macOS |

---

## 16. Deferred to implementation
Repository layout, tooling, CI, migrations, libraries, thumbnail format, file naming, log format,
health checks, translation libraries and where the Entra credential is kept were decided in §14.
Still open for the implementation stage:
- Physical database schema, reviewed with each milestone (sessions and sign-in attempts agreed
  2026-12-11, M2; franchises, stores, users and the history log 2026-12-12, M3).
- Release mechanics (§14.1, §14.6): how the merge finds the images its pull request's last commit built
  (the merge keeps the source tree); how the change check compares with the last release; the deploy
  script; how long the deploy waits for the health endpoint; how far back a rollback may go once
  migrations have run; how staging APKs are numbered (they are built before a version exists, e.g. from
  the workflow's run number, which always increases).
- API design (in the OpenAPI files, §14.1): paths, payloads, SSE event names, error codes, versioning
  scheme of the TV endpoints. The admin API's conventions are agreed (§14.2, 2026-12-09); each
  milestone's endpoints are reviewed with it (sign-in and session: 2026-12-11, §4.3).
- Folder layout inside the images folder.
- Translation file format of the TV app (Android string resources are the natural choice).
- Exact backoff and jitter values within the agreed ranges, and the exact network-back window (§10.5);
  how often a failed renewal is retried.
- Dead-connection timeouts: the TV's (about 75 s without a heartbeat, as in the PoC, §10.2) and the
  server's HTTP/2 ping interval and answer timeout (§14.2).
- How long connection gaps are kept (at least a week, §10.7).
- How the GitHub environment's variables are passed to the TV app build (§14.5).
- Rate limiting and stream caps (implementation of the agreed limits).
- Whether GUI pages other than the Dashboard update live (only the Dashboard is specified).
- Where the staging marker sits on the TV's screen (§11.7).
- Prepared pictures (§11.7): encoder settings (frame rate, bitrate, compression cap, number of refining
  frames), the file format, and padding for sizes an encoder refuses (e.g. 1366 wide).

---

## 17. Open points
Open points are listed here with a recommendation and referenced from the sections that depend on
them as "→ O*n*".

**O12 — Backup tool and destination** (§3.8, §13.2, §14.6). Set aside by the user on 2026-12-04.
- Recommendation for the tool: **restic**. It encrypts and deduplicates (images rarely change, so weekly
  backups stay small), and `--keep-weekly 8 --keep-monthly 12` is exactly the agreed schedule. Weekly run
  from a systemd timer on the host: `pg_dump`, then restic backs up the dump with the images and secrets
  folders. `deploy/` holds the script, the timer and the restore procedure.
- Destination, to be chosen (cost, where the data may legally be stored, who controls access): another
  machine over SFTP; S3-compatible storage (e.g. Backblaze B2, Hetzner Storage Box, Wasabi); or Azure
  Blob Storage.
- The agreed rules (§13.2) apply regardless: weekly, 8 weekly + 12 monthly copies, encrypted and
  access-restricted, restore tested.

O1–O11, found while compiling this specification, were all resolved on 2026-12-04 as recommended:
O1 server chain checked by expiry only (§9.3, §9.4) · O2 re-key request moves to Pending when the old
record expires (§5.8, §9.7) · O3 rollback entry shows the restored 1080p (§7.6) · O4 slot creation also
logs `image_uploaded` (§6.7) · O5 deleting an archived TV logs `revoked`, later `deleted` by System
(§6.4, §6.7) · O6 code = 8 Base32 characters, `ABCD-EFGH` (§2) · O7 one thumbnail per upload, also the
GUI preview (§7.6) · O8 narrowed placeholder entry in Needs attention (§12.3) · O9 keep the current
image until its replacement is complete (§10.4, §10.6) · O10 "Update available" bottom-left (§11) ·
O11 no Rollback on empty-set versions (§7.4, §6.7, §12). O10's note now appears only where Android
insists on confirming an update (§11.12).

O13 (scheduled menu rollout) and O14 (when automatic app updates install), opened on 2026-12-05, were
resolved the same day by **update plans** (§5.11, §6.8, §11.12, §12.15).

O16 (how a TV in launcher mode gets chosen as the home app), opened on 2026-12-07, was resolved on
2026-12-08: right after registration, with launcher mode on, the app opens the home app selection by
itself, once (someone is at the TV then); otherwise it never asks by itself, and someone uses the staff
screen's **Set as home app**, prompted by the "Setup unfinished" note and Needs attention (§11.3,
§11.14). Option (b), the app asking Android for the home role whenever its screen is shown, was
rejected (§15.2). On 2026-12-09 the selection moved before the installation right after registration
(§11.12, §15.1).

O15 (how the TVs reach the server: the public TV port or the company VPN), opened on 2026-12-06, was
closed on 2026-12-08 as **not a design question**: the app, the server and the certificates are the
same either way; only DNS and the host's network set-up differ. The route is chosen at deployment, the
VPN recommended (§3.3; the VPN set-up in §13.5).

O17 (a leaked server TLS key), opened and resolved on 2026-12-08 as recommended, option (b): the TV
refuses a server certificate older than the newest it has accepted, and a leak is answered with a new
server certificate at once (§9.3, §9.14, §13.1, §13.2). Rejected: (a) accepting the risk, and (c) a
shorter server certificate lifetime with more manual ceremonies.
