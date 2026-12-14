# Online TV Menu — Implementation Plan

| | |
|---|---|
| **Status** | Draft for review (2026-12-04), updated with the answers to Q1–Q7 (§6) and with the spec's additions of 2026-12-05 (update plans, video-layer display, unstable networks). All PoCs done (P1, P2, P3 on 2026-12-08; P5 on 2026-12-05; P4 dropped); M0 done (2026-12-08); M1 next. 2026-12-06: the store networks are the user's own, P4 dropped (SPEC §3.3). 2026-12-08: SPEC O15 and O17 closed. 2026-12-09: spec review recorded (staging, two release tracks, app plan releases). |
| **Behaviour** | `docs/SPEC.md` is the only full record; `CLAUDE.md` is the working guide. This plan changes no decision in them. Where it needs one, it asks (§6). |
| **Technology** | As agreed in SPEC §14. |

Rules for the plan:
- **Proofs of concept first** (§3): the assumptions that could force a redesign are tested before the
  main application is built on them.
- **Small increments**: every task ends with something that can be tested on its own, usually by an
  automated test, sometimes by a manual check named in the task.
- **The spec's tables are the tests**: the operation reference (SPEC §6.7), the TV reactions (§10.6) and
  the start-up table (§11.5) become table-driven tests in the milestone that implements them.
- **No speculative structure**: a folder, package or abstraction is created when the first task needs it.
- **Unstable networks are normal** (SPEC §1.4, a hard requirement): every milestone that touches the TV
  protocol tests dropped connections, at any moment of every exchange (registration, stream, re-check,
  download, renewal, APK download), and its acceptance includes recovering without anyone touching
  the TV. `tvsim` gets a mode that drops connections at random.

---

## 1. Assessment

### 1.1 Repository at the start (2026-12-04)
- Two files: `CLAUDE.md` (~70 KB) and `docs/SPEC.md` (~2,000 lines); 12 commits on `main`.
- No GitHub remote yet, no `.gitignore`, no `.gitattributes` (Git warns that line endings will change to
  CRLF on this Windows machine), no README, no code.

### 1.2 Is the documentation sufficient?
- **Behaviour: yes.** Every operation has its permissions, preconditions, history entries and SSE events
  (§6.7); the TV's reactions (§10.6), start-up states (§11.5), screens and texts (§11.6–11.7) and GUI
  pages (§12) are specified. That is enough to write tests before code.
- **Contracts: not yet, by design** (§16): API paths and payloads, SSE event names, error codes, the
  database schema. They are produced inside the milestones. The OpenAPI file of each part is written
  and reviewed **before** its handlers.
- **`CLAUDE.md` was large for an auto-loaded file** (~70 KB, every session, double edits). Done (Q5): it
  is now a short working guide, and SPEC is the only full record.

### 1.3 Requirements the spec didn't state (agreed defaults)
Details code needs. Agreed (Q7) and recorded in SPEC §1.3, §5.1, §9.2 and §12.1.

| Item | Proposed default |
|---|---|
| Name and description length | Names 1–100 characters, trimmed, no control characters; descriptions up to 2,000 characters |
| Long lists and history | Paged on the server, 50 per page; history newest first |
| Browsers | Current Chrome, Edge, Firefox and Safari |
| Product name | "Online TV Menu" in the GUI and as the TV app's label; a simple placeholder icon |
| Visual design | Mantine's default theme; no mock-ups |
| Accessibility | Usable by keyboard, labelled controls (Mantine's defaults); no formal standard |
| Time endpoint | Rate-limited per network address (default 60 per minute, in the server config like the other limits) |
| Existing data | None to import; the system starts empty |

### 1.4 Implementation decisions this plan makes (within the spec)
- **One server instance.** The SSE hub, rate limits, online state and timers live in memory, in one
  process. This matches SPEC §1.3; a second instance would need a redesign.
- **Background jobs**: one in-process scheduler, running every minute: certificate expiry, deletion of
  revoked records, request expiry (7 days), offline marking (5 minutes), and update plan releases
  (menu and app; all releases due at the same moment in one transaction, SPEC §6.8). Jobs use the same
  transactions and row locks as users' operations (SPEC §14.2–14.3).
- **Start-up order**: migrations → certificate-journal replay → overdue plan releases (a one-off plan
  whose time passed while the server was down fires once; missed recurring times count as one) →
  listeners open. TVs then learn the new state through their re-check on reconnect.
- **Events**: each operation returns the SSE events it causes; they are published after its transaction
  commits. No event-bus abstraction.
- **Errors**: every API error is `{code, params}`, rendered by the GUI (SPEC §11.13).
- **Files**: deleted after the database commit. A crash in between leaves an orphan file, which is
  harmless; no sweeper is built unless one becomes necessary.

### 1.5 Technical risks
| # | Risk | Impact if wrong | Handled by |
|---|---|---|---|
| R1 | Android Keystore EC keys can't be used for client TLS through OkHttp on our TV models. **More likely on off-brand TVs** (Q2): Keystore implementations vary, often software-only | The whole TV authentication design | P0, PoC P1 |
| R2 | The custom trust manager (expiry only, exactly three certificates, role check) misbehaves under Android's TLS stack | TVs can't connect, or check too little | PoC P1 |
| R3 | **Android 15 may require a visible overlay window** before an app with "Display over other apps" may bring an activity to the front (I believe this exemption was tightened; to verify) | Wake-to-menu, return after 15 minutes and restart after a crash on Android 15 TVs | PoC P2 |
| R4 | TV firmware stops the foreground service, blocks start on boot, or sends no screen-off signal. **More likely on off-brand firmware** (Q2). **Seen on the sample (2026-12-04)**: an app that leaves the screen is killed within about a second ("too many cached processes") | TVs go offline or stay hidden | P0, PoC P2 |
| R11 | The off-brand sample runs an Android older than 11 (spec minimum), plain Android instead of Android TV, or hides the "Display over other apps" / "Install unknown apps" settings | Spec §11.1 / §11.2 assumptions | P0 (inside the P1.2 app) |
| R12 | **No adb on the TVs** (apps are sideloaded from a USB drive or the web, 2026-12-04). SPEC §11.14 names adb as the fallback for granting the two permissions; if a TV hides either settings screen, there is no fallback | A TV model can't get the permissions it needs | P0 (inside the P1.2 app) checks both screens; result goes to SPEC |
| R13 | **The firmware draws apps at 1280 × 720 on a 1920 × 1080 panel** (sample, 2026-12-04): the whole interface is scaled up, so menu text loses detail | Menus hard to read: a core requirement | **Resolved by P5** (2026-12-05): the TV encodes each picture and shows it through the video layer at the panel's resolution (SPEC §11.7). Still checked per model in P2 |
| R14 | **The video-layer display varies by model** (SPEC §11.7): no usable encoder, sizes refused (1366 wide), slow encoding, a video plane that is scaled too, or picture processing that alters it | Menus below full resolution, or shown wrongly, on some models | P2 per model; the normal-view fallback and the Admins' display path setting (SPEC §11.7) |
| R5 | Store networks block port 8443, **inspect TLS** (breaks client certificates), or cut idle connections | TVs can't connect, or reconnect constantly | **Resolved** (2026-12-06): the store networks are your own: the port is allowed, nothing inspects TLS. If the upstream provider blocks the port, the company WireGuard VPN carries the TV traffic (a deployment choice, SPEC §3.3). P4 dropped; M9's week-long run in a store tests the real path |
| R6 | Assigning Entra groups to app roles needs Entra ID P1 or P2 | — | **Resolved**: the tenant has P1 (Q1). P3 still checks the flow |
| R7 | The Avast APK libraries are unmaintained (SPEC §14.2, "to verify") | Fall back to `apksigner` with Java in the image | Start of M10 |
| R8 | "Special use" foreground services can't start from boot on Android 15 (SPEC §14.5, "to verify") | No start on boot | PoC P2 |
| R9 | Let's Encrypt via TLS-ALPN needs port 443 reachable from the internet; an on-premise host behind NAT needs forwarding. No host exists yet (Q3) | No GUI certificate | M12 |
| R10 | Release APKs are signed by hand: a missed step or a wrong key | TVs can't update; a key change is unrecoverable | Release checklist in M10 |

---

## 2. Overview

```
M0 Repository ─► P0 inspect the TV sample ─► P1 mTLS PoC ─► P5 full resolution ─► P2 TV runtime PoC
                 P3 Entra PoC (local)       (before the milestones that rely on them)
                 P4 store field test: dropped (2026-12-06), covered by M9's week-long run in a store
M1 Server foundation ─► M2 Sign-in ─► M3 Franchises & stores ─► M4 GUI foundation
   ─► M5 Image-slots & placeholders ─► M6 PKI & registration ─► M7 TV operations & protocol
   ─► M8 TV pages ─► M10 App updates ─► M11 Dashboard ─► M12 Production deployment ─► M13 Pilot
M9 TV app: starts once M7's TV API is written down; runs alongside M7–M8
```

---

## 3. Proofs of concept

PoC code lives in `poc/`, is not production code and has no tests beyond what proves the point. Each
PoC answers one question. Its result (pass, or what failed) is written into the spec as a finding. A
failure goes back to you for a decision before any milestone that relies on it. Code that turns out
well (the CA tool, the trust manager) is rewritten properly, with tests, in its milestone.

### P0 — Inspect the TV sample (R1, R4, R11, R12)
**Question**: is the off-brand sample what the spec assumes?

**Changed 2026-12-04**: there is no adb, so the P1.2 app collects these facts itself (a diagnostics
page, also sent to the PoC server as a report) instead of reading them over adb.

Record:
- Android version and API level (spec minimum: Android 11, API 30);
- Android TV / Google TV or plain Android; Google services present or not;
- whether the "Display over other apps" and "Install unknown apps" settings screens can be opened
  (without adb they are the only way to grant the permissions, R12);
- Keystore: EC P-256 key generation works; security level (software, TEE, StrongBox);
- the resolution apps can draw at, and the panel resolution;
- the Android ID.

**Pass criteria**: Android 11 or later and a working Keystore EC key. Anything else found goes into P2's
matrix. Below Android 11, the spec's minimum conflicts with the hardware: that comes back to you.

### P1 — Mutual TLS between the Go server and an Android TV (R1, R2)
**Question**: can the TV app authenticate with a non-exportable Keystore key, check the server by our
own rules, and keep an SSE stream open?

- **P1.1 Go side** (no hardware needed; **done 2026-12-04**, `poc/p1-mtls/`, all criteria pass): a mini CA (root; server intermediate, server-auth only,
  pathLen=0; TV intermediate, client-auth only, pathLen=0; server certificate). A TLS listener that
  accepts an optional client certificate and trusts two TV intermediates. A record check by
  fingerprint that answers "unknown" or "revoked". Certificate-request signing, a time endpoint, and
  an SSE endpoint with 30 s heartbeats. Exercised by Go test clients.
- **P1.2 Android side**: a Keystore EC P-256 key without validity dates; a certificate request through
  Bouncy Castle; the key manager; the custom trust manager; an OkHttp SSE client with heartbeat
  timeout and reconnect.
- **P1.3 Run** on the sample TV (and later every other model), and on an Android 11 emulator. The server
  runs on the development machine in the same network as the TV.

**Result (2026-12-08): P1 passes.** The 24 h run on the sample: the stream open 99.88 % of 24 h 02 min
(from 2026-12-07 18:08), through the router's nightly reboot at 04:00 and a second one by hand at 14:35;
all 13 failures fell in those two reboots, each time back within seconds of the network. Its findings
are in the spec already (SPEC §1.4, §10.2, §10.5, §13.3, §14.2).

**Status (2026-12-04)**: P1.2 built (poc/p1-tv/, with P0's diagnostics, a crash and exit-reason log,
and self-update from the PoC server). On the sample, every criterion below passes except the 24 h run.
The findings go into the spec as one batch when P1 is complete.
- First 24 h run, from 2026-12-04 21:16: the stream stayed up without a single reconnect until the
  router's **nightly reboot at 04:00**. The development PC then stayed off the Wi-Fi until about
  09:50, so the server couldn't be reached. The TV app kept retrying, and reconnected within a second
  of the server becoming reachable again. The run doesn't count.
- The server log now records every connection and request, why each stream ended, how long a TV was
  away, a warning when a TV isn't back within 2 minutes, and a warning when the server's own address
  disappears. The 24 h run is postponed to later on 2026-12-05.
- Store networks reboot nightly too (about 04:00), so this is a criterion for every TV, below and in
  P2 and in M9's week-long run in a store (which replaced P4), and a finding for the spec batch.
- **Second TV model** (`t950s_be30ae`, 2026-12-05): reports Android 14, but its build fingerprint is a
  MediaTek board's with an Android 9 build ID; 1280 × 720 panel; Keystore key in secure hardware (TEE);
  neither permission screen exists, "Install unknown apps" is granted anyway. **Silent updates don't
  work**: Android asked for confirmation on all 4 updates, also after the app had become its own
  installer (the first sample: silent 4 of 4). The app restarted by itself after every update on both.
- The PoC apps now update themselves and can be driven from the PoC server (`poc/README.md`): results
  and reports no longer need anyone at the TV.

**Pass criteria**
- Request, signing and connection work on every TV model. Whether the key is in secure hardware is
  recorded, not required.
- With the TV's clock set to 2020 and to 2035, the app still connects: the TV's clock is never used.
- A server certificate whose "not before" lies after the last known server time is **accepted**. An
  expired server certificate, a chain of four certificates, and a chain through the TV intermediate
  are **rejected**.
- An expired client certificate fails in the handshake. "Unknown" and "revoked" reach the app as
  answers it can tell apart from a network error.
- The SSE stream stays up for 24 h on a home network with heartbeats every 30 s. It reconnects by
  itself after a server restart and after the network's nightly reboot (04:00, as in the stores),
  without anyone touching the TV. The server PC must rejoin the network by itself too, or the run
  doesn't count.
- Clearing the app's data removes the key, confirming the re-key assumption (SPEC §9.7).

### P5 — Full-resolution menu on a TV that draws apps at 720p (R13) — next after P1
**Question**: can the app show the menu image at the panel's full 1920 × 1080 on a TV whose interface
runs at 1280 × 720, without adb or system settings?

First, look for a "UI resolution" or "screen resolution" option in the TV's display settings (separate
from the output mode); if one exists, note it and still run the test, since it would be a manual step
on every TV.

A **Resolution test** in the P1 app shows a full-screen test pattern (1-pixel lines, a fine
checkerboard, small text) in turn:
1. in a normal view (the 720p baseline);
2. on a SurfaceView with a fixed 1920 × 1080 buffer;
3. only if 2 doesn't help: through the **video layer**: the pattern encoded on the TV as a single video
   frame (MediaCodec) and decoded to a surface, which Amlogic chips show at the panel's resolution.
   Rotation for portrait TVs happens before encoding.

**Status (2026-12-05)**: modes 1 and 2 built into the P1 app (poc/p1-tv/, "Resolution test"), with a
variant 2b: the SurfaceView on top of the window instead of behind it, since that may put it on another
hardware layer. **Run on 2026-12-05**:
- The sample has no "UI resolution" setting: not an option.
- Mode 1 is drawn at 1280 × 720 and shows the scaling artifacts expected from 720p scaled up to the panel.
- Modes 2 and 2b really got a 1920 × 1080 buffer (log), but **look worse than mode 1**. The firmware
  composes the whole screen at 720p, so the buffer is scaled down and then up again.
- Mode 3 (video layer) built: the pattern is encoded on the TV as a 15-frame H.264 clip at the
  panel's size, then decoded onto a SurfaceView. **First run: the sharpest of all modes**. The 1-px lines
  have an even pitch, so the video layer reaches the panel at full resolution. The remaining artifacts
  start exactly at the first pattern row, even on the frame line at the edge: that is the encoder running
  out of bits, not scaling. Rebuilt with 1 frame/s (the whole 40 Mbit/s per frame), 10 refining frames
  and a quantiser cap of 12 where Android supports it. **Second run**: the key frame grew from about 52
  KB to 588 KB (the refining frames were empty: nothing left to add), encoding took 6.5 s, and it looked
  **no different**. So compression isn't the limit; the remaining texture is most likely the panel's own
  pixel structure and camera moiré (curved bands). Decoder: `c2.amlogic.avc.decoder`, 1920 × 1080 without
  cropping; encoder: Android's software `c2.android.avc.encoder` (no hardware encoder found).
- On closer look (photos, 2026-12-05) the distortion appears **only on the screen lines that run through
  the first pattern row** (1-px lines and checkerboard), even on the frame line at the left edge; the
  second row (2-px lines, text, circles) leaves the frame line clean. Most likely the TV's own picture
  processing on the video plane (noise reduction, sharpness, deinterlacing react to alternating 1-px
  patterns), not our pipeline. To try: sharpness 0, noise reduction off, a PC / Game / Standard picture
  mode. Text, circles and 2-px lines, i.e. real menu content, look clean: **sharpness criterion met**.
- Still open for the pass criteria: replacing the image without a black flash or delay, and surviving an
  app restart. Built: mode 3 with pictures A and B (▲ swap on the same decoder, ▼ on a new one, times
  logged), clips saved to files and loaded after a restart, the test reopening in the last mode. **Run on
  2026-12-05: no black flash in any case.** Swap on the same decoder: picture on screen 170–310 ms after
  the key; on a new decoder 460–1010 ms. After a restart: clip loaded from its file in 46 ms, picture on
  screen about 1 s after the screen appeared.

**Result (2026-12-05): P5 passes** on the sample. Menus can be shown at the panel's full resolution
through the hardware video decoder, swapped without a flash, and restored quickly after a restart.
Encoding a picture on the TV takes 6–10 s (software encoder only). **Decided 2026-12-05**: the TVs
encode themselves, according to their capabilities, in the background, once per image; the result is
persisted and shown at once on later starts (SPEC §11.7). Seen on the way, for P2: after standby the app was **not reopened
automatically** (the PoC app has no start-on-wake), and starting it was slow and sluggish at first; the
log showed no network at its start.

**Second TV model** (`t950s_be30ae`, 2026-12-05): Android reports a 1280 × 720 output, and apps are
drawn at 1280 × 720, so every mode is 1:1 and the video layer gains no sharpness. Preparing and
showing still work, faster than on the sample: encoding 7.1 s (2.3 s the second time, same software
encoder), swap on the same decoder 135–142 ms, on a new decoder 281–356 ms, picture back 289 ms after
reopening, no flash. But the 1-px patterns show even bands in both directions, **seen by eye and in
mode 1 as well**: something scales the picture after the app. Not overscan (the frame is fully visible on
all four sides) and no picture-size setting exists, so most likely a **1366 × 768 panel behind the
720p output**, stretched by about 7 %: nothing the app can change, since the chip offers only 1280 × 720
output. Menus look slightly soft there; 1-px detail shows bands. Finding: Android doesn't report the
panel's real resolution on such models (the reported 1280 × 720 is still what menus are displayed at, as
SPEC §5.7 defines it).

Judged by eye on the TV (no screenshots without adb): at real 1080p the lines are crisp and even;
scaled from 720p they blur or form stripes.

**Pass criteria**: one of the methods shows the pattern at full resolution, reliably (no flicker or
delay when the image is replaced, survives the app being restarted). The result changes SPEC §7 (which
image size a TV gets) and §11 (how the menu is drawn); it comes back to you as a decision. If none
works, the options are a different TV model or menus designed for 720p.

### P2 — TV runtime on real hardware (R3, R4, R8)
**Question**: does the app's runtime model (SPEC §11.1–11.3, §11.11–11.12) hold on our TV models?

Checked on each model, recorded as a matrix:
- The "special use" foreground service starts on boot, on Android 11 and on Android 14 or 15 if
  available.
- The service stays connected for 8 h while another app (e.g. YouTube) is in front.
- Screen-off and screen-on signals arrive in standby. Whether the network stays up in standby is
  recorded.
- With "Display over other apps", the menu comes to the front on boot, on screen-on and after the
  15-minute timer. On Android 15 this checks R3. If it fails, try the known workaround (briefly showing
  an overlay window) and bring the result to you.
- The resolution the app can draw at, compared with the physical panel (e.g. on a 4K TV).
- The video-layer display (SPEC §11.7, from P5) on each model: full panel resolution, which encoder and
  decoder, preparation time, flash-free switch, the picture back at once after a restart. Sizes like
  1366 × 768 (not a multiple of 16): does the encoder accept them, or is padding needed?
- A newer APK installs through PackageInstaller without anyone pressing a button (SPEC §11.12), and the
  app restarts by itself. Recorded per model: is the first update after sideloading silent, does the
  one-time reinstall right after registration make the later ones silent, or does Android ask on every update
  (as on the second TV model, P1) (SPEC §11.12)? On Android 11 the
  confirmation path (note, OK) works.
- The "Install unknown apps" grant flow works.
- The Android ID survives a reinstall signed with the same key.
- The screen stays on (no screensaver) while the menu is shown.
- After the network goes down and comes back (router reboot, as every night in the stores), the TV
  rejoins the Wi-Fi by itself and the app reconnects: with the menu in front, with another app in
  front, and in standby.
- What standby is on each model: the app kept running, or ended (on the sample, 2026-12-05, the app was
  gone after standby and starting it was slow at first). The menu must come back by itself after a wake,
  and quickly: measure the time from wake to menu, also with the video-layer display from P5.

**Pass criteria**: every cell of the matrix passes, or has an agreed workaround or an agreed
limitation, e.g. "model X goes offline in standby".

**Result (2026-12-08): P2 passes** on both models: every cell below passes or is an agreed limitation
(the force-stop in standby outside launcher mode, SPEC §11.3; the second model's update confirmations,
SPEC §11.12). The last two rows were run by hand that afternoon (router reboot, screen staying on);
finding in SPEC §11.7.

**Status (2026-12-07)**: running on both models (sample `t950s_be311`, "SMART_TV"; second
`t950s_be30ae`), with the P2 app (poc/p1-tv/, version name `p2`). The PoC server moved to
10.0.1.12; the TVs reach it through NAT. Findings went into the spec the same day (SPEC §10.5, §11.1–11.3,
§11.7, §11.11, §13.3, §15, O16).

| Check | Sample | Second model |
|---|---|---|
| Foreground service ("special use") | ✓ | ✓ |
| Menu to the front from the background, without "Display over other apps" (the screen doesn't exist on either) | ✓ 1.7 s | ✓ 1.4 s |
| Crash → restart → menu | ✓ picture 5.3 s | ✓ 3.6 s |
| 15-minute return | ✓ 1.2 s after the timer | ✓ 1.4 s |
| Start on boot (real power-off) | ✓ menu 8 s after "boot completed" | ✓ 3 s; no network for the first ~50 s |
| Standby → wake, normal mode | ✗ the firmware force-stops the app 1 s after standby; manual start needed (accepted) | ✗ same |
| Standby → wake, launcher mode (app is the default home) | ✓ not stopped; menu 2.9 s after screen on | ✓ menu 0.4 s |
| Network back after the wake | ~10 s; streams 5–6 s later (network-back reconnect) | ~10 s; streams 0–7 s later |
| Video layer | ✓ 1920 × 1080 (interface 1280 × 720) | normal view: interface already at the display size |
| Silent updates | ✓ (also right after a USB reinstall) | ✗ confirmation every time (adb install avoids it) |
| Router reboot with the menu in front (by hand, 14:35, 2026-12-08) | ✓ menu stayed in front throughout; Wi-Fi gone 19 s; stream back 6 s after the network (41 s without a stream). A second blip at 14:36:58 (Wi-Fi gone 2 s): back 10 s later | ✓ same; this time the TV kept the Wi-Fi (0 s without it); stream back 6 s after the network notice (35 s without a stream). The second blip broke the new connection without any network notice on this TV: noticed by the 75 s heartbeat timeout, back 1.4 s later (14:37:50) |
| Router reboot with another app in front (04:00, 2026-12-08) | ✓ Wi-Fi back after 15 s (plus a 2 s blip); stream 3 s after the network, 04:02:15. The router stopped routing ~04:00 while the Wi-Fi stayed up, so the dead stream was noticed only by the 75 s heartbeat timeout | ✓ the app reconnected 2 s after the network, 04:06:53, but the TV took **5 min 44 s to rejoin the Wi-Fi** (the sample was back on the same Wi-Fi at 04:01:43) |
| 8 h connected with another app in front | ✓ 14.5 h with the settings in front: 100 % until the reboot, 99.91 % overall, 6 failures all at 04:00 | ✓ same: 100 % until the reboot, 99.42 % overall (the 6-minute Wi-Fi rejoin), 9 failures all at 04:00 |
| Android ID after uninstall and reinstall (same signing key) | ✓ (checked by the user during an earlier run) | ✓ same ID (2026-12-08, adb); the Keystore key went with the app ("TV key: none"), so it registered again with a new code (HYC3-ISY2); launcher mode was off and Android had no default home app any more, both restored |
| Screen stays on with the menu in front (no screensaver) | ✓ menu visible 3 h 18 min without a break, the CPU never asleep | ✓ 2 h 39 min, although the firmware's screensaver is set to start after **1 minute**: the menu window's keep-screen-on holds it off (Android's power service lists the wake lock under the app) |

Also found: Android versions reported falsely (16 / 14), the encoder's reported size limits wrong, the
second model's clock starts at 17 Sep 2025 on every boot, its model name changes between boots, and the
PoC app's main thread was blocked at start-up by diagnostics, HTTP client set-up and the log (moved off
it; a watchdog now logs every block over 0.5 s). adb works on the second model over the network
(enabled by the user), so R12 doesn't hold for it. The PoC server noticed both dead connections of the
04:00 reboot within 30–40 s through HTTP/2 pings (`PingTimeout` 15 s), not a TCP timeout (2026-12-08).

### P3 — Entra sign-in with app roles (R6)
**Question**: does the specified role model (two groups → app roles → `roles` claim) work in your
tenant? Runs locally: Entra accepts `http://localhost` redirect addresses, so no public host is needed.

**Pass criteria**
- go-oidc with PKCE signs in against a single-tenant app registration.
- The ID token carries `roles` for users in the groups.
- After a group change, the next refresh returns the new roles.
- Disabling the user makes the refresh fail with an error that is clearly a **rejection**, distinct
  from a network failure.

**Result (2026-12-08): P3 passes** (poc/p3-entra/, built and run while P2 waited for its last night,
with your agreement: the two don't touch each other). In the company tenant, with a test user:
- sign-in with PKCE → `roles` `[MenuManager]`;
- added to the Admins group → the next refresh 1–2 minutes later: `[MenuManager, Admin]`, Admin;
- removed from both groups → the first refresh: no roles ("session would end"); signing in again works,
  with no roles → not authorized (Assignment required: No);
- refresh through a dead network → "can't reach Microsoft", session kept;
- account disabled → the first refresh: HTTP 400 `invalid_grant`, AADSTS50057 → rejected, session ends.
Findings in SPEC §4.3 and §13.5.

### P4 — Store-network field test (R5) — dropped (2026-12-06)
It asked whether real store networks let the TVs' traffic through unchanged, since a blocked port or TLS
inspection would have forced a redesign. The store networks are your own (port allowed, no TLS
inspection), so what remains is configuring the path the TVs take: the public TV port or the company
WireGuard VPN (a deployment choice, SPEC §3.3). Its pass criteria (connected at least 99 % of the time, every reconnect
explained, back within minutes after every nightly reboot) moved to M9's week-long run, which now
takes place in a store over that path (revised there on 2026-12-08 to count only the time a TV's screen
is on).

---

## 4. Milestones

Each milestone lists its tasks (each separately testable) and its acceptance criteria. "Op-reference
tests" are the table-driven tests built from SPEC §6.7.

### M0 — Repository setup (done 2026-12-08)
- **T0.1** `.gitattributes`: LF line endings, binary for images, APKs and keystores. Root `.gitignore`:
  secrets, keys, `.env`, OS and editor files; each part (`server/`, `web/`, `tv/`) adds its own
  `.gitignore` when it is created. A README with the folder layout and a pointer to the spec.
  Revised 2026-12-09: `export-ignore` for `poc/`, `CLAUDE.md`, this plan and the spec (SPEC §14.1).
- **T0.2** GitHub repository `miloradowicz/online-tv-menu`. Done. Revised 2026-12-08 (Q6): **public**;
  `main` renamed to **`dev`** (default branch, direct commits); **`release`** only through pull requests
  (ruleset: no direct push, force-push or deletion; CI must pass; one approval, which admins may skip
  when merging); workflows from outside contributors need approval (SPEC §14.1). Done 2026-12-08: a
  direct push to `release` is refused.
- **T0.3** A GitHub Actions workflow skeleton (`.github/workflows/ci.yml`) on pushes to `dev` and pull
  requests to `release`: text files stored with LF, nothing committed that `.gitignore` excludes. Each
  part adds its job when it appears. Done: first run passed 2026-12-08. Revised 2026-12-09 (SPEC §14.1):
  also on pull requests to `dev` (Dependabot, outside contributors); every job runs every time, and
  each new job is added to the ruleset's required checks. `ci.yml` changed the same day.
- **T0.4** `poc/README.md` with the PoC rules (§3). Done.
- **T0.5** Supply chain (SPEC §14.1): `.github/dependabot.yml` (GitHub Actions to begin with; each part
  adds its ecosystem when it appears), actions pinned to commits, and a tag ruleset (no moving or
  deleting tags). Done 2026-12-09; the ruleset was tested with a probe tag.

**Acceptance**
- The repository is on GitHub and CI passes. **Met** 2026-12-08.
- `git ls-files --eol` shows LF for all text files. **Met** (checked by CI).

### M1 — Server foundation
- **T1.1** `server/` Go module: configuration (file + environment), `slog` JSON, graceful shutdown.
  Unit tests for the configuration. Done 2026-12-09: environment `OTM_VERSION` and `OTM_SECRETS_DIR`,
  `server.json` with the three per-address limits as its first settings (SPEC §14.2); stop on SIGTERM
  checked on Linux.
- **T1.2** Two listeners: admin (plain HTTP on the internal network) and TV (TLS with a development
  certificate). Health endpoints and the `healthcheck` subcommand. Test: admin routes don't exist on the
  TV listener and vice versa. Agreed 2026-12-09: `GET /health` on the admin listener only, outside
  `/api/` (not reachable through Caddy), answering `{"status", "version"}`; `healthcheck` checks it
  and a TLS handshake on the TV listener and prints the version (the deploy reads it with
  `docker compose exec`); addresses `OTM_ADMIN_ADDR` (`:8080`) and `OTM_TV_ADDR` (`:8443`); the TV
  listener's full-chain file `root.server-ca.tv-listener.crt` and its key (SPEC §3.6), chain checked
  at load; tests write a throwaway chain. Done 2026-12-09 (tests also with the race detector on Linux).
- **T1.3** PostgreSQL: pgxpool, goose migrations embedded and applied at start-up, sqlc wired up, and a
  testcontainers helper. A CI check that the migrations present at the last software release are
  unchanged (SPEC §14.2). Done 2026-12-09, except sqlc: it is wired up with the first query (M2), since
  there is no table yet. PostgreSQL 19; the database URL in `OTM_DATABASE_URL` without the password,
  the password in a secret file named by `OTM_DATABASE_PASSWORD_FILE` (SPEC §14.2); connect and migrate at start (no migration yet: the schema comes with
  M2 and M3, reviewed first); `/health` answers 503 `failing: ["database"]` while the database doesn't
  answer; `dbtest` gives each test its own database in one container per test binary.
- **T1.4** `api/admin.yaml` (first: health) with oapi-codegen. CI fails if generated code is out of date.
  Done 2026-12-09: the admin API's conventions reviewed and written at the top of `api/admin.yaml`
  (SPEC §14.2); OpenAPI 3.1, oapi-codegen v2.9.0 strict server on `net/http`, generated into
  `server/internal/adminapi` and committed; JSON through `encoding/json/v2`, unknown names refused;
  error answers are codes, an enum (`ErrorCode`, OpenAPI 3.1 `oneOf` + `const`, each code with its
  params) with a Go constant each: 400 `request.malformed` / `request.unknownField`, 500 `internal`
  with a request ID; a `Server` job in CI with the generated-code check, which T1.6 extends.
- **T1.5** Dockerfile (distroless, non-root) with an allow-list `.dockerignore`, so nothing the build
  doesn't need (`poc/`, the working documents) enters its context (SPEC §14.1); a development
  `docker-compose.yml` with server and db, health checks and log settings. Done 2026-12-10:
  `server/Dockerfile` (distroless static-debian13 nonroot, 24 MB, digests pinned, `HEALTHCHECK` in the
  image), `compose.yaml` at the root, `cmd/devsecrets` for the throwaway secrets in `dev/`, the
  password file as a Compose secret for both containers (SPEC §14.6); Dependabot for both image pins.
  Checked by hand: both healthy; `/health` 503 while the database is stopped and 200 again after it
  restarts, without restarting the server; graceful stop with exit 0; data and password kept across
  `down`/`up`; no secret in either container's environment; the build context holds only the
  server's sources. On a native Linux engine (Docker-in-Docker; WSL's Docker Desktop can't mount
  WSL files): files owned by the developer stop the server ("permission denied", named) until
  `OTM_DEV_UID` is set; with the secrets owned by 65532 (mode 700/600) and a fresh database, `db`
  initialises from the password file, enforces it over the network, and the server is healthy.
- **T1.6** CI: vet, tests with a real Postgres, image build (a job in `ci.yml`). Done 2026-12-10: the
  `Server` job (a required check of the release ruleset) runs, after the generated-code check:
  `gofmt` and `go mod tidy -diff`, `go vet`, `go test -race` (the database tests through
  testcontainers on the runner's Docker), and `docker build` of the image (not pushed: T12.2). The
  tidiness check found `oapi-codegen/runtime` marked indirect; fixed. Coverage gaps closed: the
  command line (`command`, split from `main`), the health check through its entry point, a start that
  fails on a taken TV port and releases the admin port; `cmd/server` 76.7% → 88.0%. No coverage
  minimum in CI (SPEC §14.7 asks for tests by subject).

**Acceptance**
- `docker compose up` brings server and db to healthy.
- CI runs the database tests against real Postgres.
- Code generation is reproducible.

### M2 — Sign-in and sessions
Reviewed 2026-12-11 (SPEC §4.3, §5.12): one migration with the tables `sign_in_attempts` and
`sessions` (no users table); routes `GET /api/sign-in`, `GET /api/sign-in/callback`, `GET` and
`DELETE /api/session`; error codes `session.none`, `csrf.invalid`, `role.notAllowed`, `notFound`,
`unavailable`, and the `SignInError` enum; the `/api/` catch-all 404; sqlc wired up with the first
query.

- **T2.1** A fake OpenID provider (Go): a test helper, plus a development command for local sign-in
  without Entra. The server points at it through its issuer address in `server.json`. Done
  2026-12-11: `internal/fakeidp` (discovery, keys, authorize, token; RS256 ID tokens with Entra's
  claims, `roles` left out without roles; PKCE S256 required; codes single use, 10 minutes; refresh
  tokens rotate, old ones stay valid as Entra's do; Entra's OAuth errors with AADSTS codes, e.g.
  `invalid_grant` AADSTS50057 for a disabled account); tests steer it (`SignInAs`, `SetRoles`,
  `SetDisabled`, `SetDeclining`, `SetOutage`: every endpoint 503, `LastAuthorize`); `fakeidp.Start`
  runs it for a test. Tested through go-oidc and oauth2, the server's own libraries (now in
  `go.mod`). `cmd/fakeidp`: four accounts (Admin, manager, both, no role), a page to pick one or
  cancel, and a page to change roles, disable accounts or switch an outage on. Both left out of the
  image's build context. Wiring it into the development Compose setup comes with T2.2, when the server
  reads it: the issuer address must be the same for the browser and the server container.
- **T2.2** Sign-in, callback and sign-out (authorization code with PKCE, state, nonce, the attempt
  bound by a cookie and used once, `prompt=select_account`). Sessions in Postgres, cookies stored as
  hashes. Cookies `__Host-`, Secure, HttpOnly, SameSite=Lax. Return to the originally requested page
  (local paths only). Sign-out ends this app's session only. Done 2026-12-11: migration
  `00001_sign_in.sql` as reviewed; sqlc v1.31.1 wired up (`go.mod` tool directive, queries in
  `internal/db/queries`, generated code committed and checked by CI's generation step; it runs on
  Windows without cgo); `internal/auth` (tokens and their hashes, cookies, the return-page check,
  which also refuses control characters, the claim → role mapping, AES-GCM sealing with the session
  id as associated data, the OpenID client). The provider's discovery is read at the first sign-in,
  not at start, so the server starts while Entra can't be reached. Configuration: `guiOrigin`,
  `oidc.issuer`, `oidc.clientId` in `server.json` (https, or http to this machine only), the secret
  files `OTM_ENTRA_CLIENT_SECRET_FILE` and `OTM_TOKEN_KEY_FILE` (32 bytes, standard base64);
  `devsecrets` writes them, and Compose runs `cmd/fakeidp` (`go run` in the Go image) in the
  server's network namespace, so `http://localhost:8081` is one issuer address for the browser and
  the server. `admin.yaml`: `signIn`, `signInCallback` (also takes `error_description`, for the log),
  `signOut`; codes `session.none` and `unavailable`; `SignInError`; the shared `Error` response.
  `access_denied` → `signIn.cancelled`. A callback that matches no attempt leaves the attempt cookie
  (it may be a later tab's); a new sign-in ends the session the browser still held. Left to their
  tasks: the CSRF check on `DELETE /api/session` (T2.5), `GET /api/session` with its schemas (T2.6),
  role enforcement (T2.3), the refresh job (T2.4), and the codes `csrf.invalid`, `role.notAllowed`,
  `notFound` with the `/api/` catch-all. Checked by hand in the Compose setup: sign-in as the Admin
  account lands on the requested page with a session (role admin), sign-out answers 204 and then 401
  `session.none`; the account with no role gets a session with no role (SPEC §4.3).
- **T2.3** Roles from the `roles` claim; Admin wins; a user in neither role gets "not authorized". The
  route → role table is tested against SPEC §4.2 (e.g. menu plans for managers too, including deletion;
  app plans and the display path setting for Admins only). Done 2026-12-11 (the claim → role mapping
  came with T2.2): `x-role` on every operation, `/health` included (`none`); `genroles`
  (`internal/adminapi/genroles`, run by `go generate` after oapi-codegen) writes `roles.gen.go`, the
  operation → role table under the names the strict server hands its middleware, and refuses an
  operation without a role or with an unknown one, so CI's generation check covers it. One middleware,
  `access`, in front of every operation: `none` passes; otherwise a session (401 `session.none`, the
  cookie cleared; 503 `unavailable` when the database doesn't answer), the place for T2.5's CSRF check,
  then the role (403 `role.notAllowed`; `manager` lets managers and admins in, `admin` admins only); the
  handler finds the session in the context. An operation missing from the table answers 500
  `internal`, never passes. sqlc query `GetSession`. `role.notAllowed` added to `ErrorCode`. Tests: the
  table equals the §4.2 test table (`wantRoles`, one line per operation, each with its §4.2 row) and
  the generated interface's operations; every check through stand-in operations of each role, with
  sessions signed in through the fake provider. No endpoint needs a role before M3, so no 403 is
  listed in `admin.yaml` yet; each endpoint from M3 lists 401 and 403.
- **T2.4** Refresh tokens encrypted with AES-GCM (key in `OTM_TOKEN_KEY_FILE`, generated by
  `devsecrets`). Hourly refresh by a background job every minute: roles updated; no role or rejected →
  session ended; unreachable → kept and retried in 5 minutes; expired sessions and attempts deleted.
  Tested with the fake provider and `synctest`. Done 2026-12-11 (the encryption came with T2.2):
  `auth.Provider.Refresh` redeems the refresh token, checks the new ID token as at sign-in and that
  it is the session's user, and keeps the old refresh token when the answer has none; an OAuth error
  answer, a missing or failing ID token, or another user is a refusal; no answer, 5xx or 429 is
  unreachable. The job (`cmd/server/refresh.go`): one goroutine started by `serve`, a round at once
  and then every minute, stopped before the pool closes; a round deletes expired sessions and
  attempts, then refreshes each due session in turn: role, name and the rotated token stored, next
  refresh in an hour; no role, a refusal or a token that doesn't decrypt → session deleted, logged
  with the reason; unreachable → next try in 5 minutes. The database not answering ends the round.
  sqlc queries `DeleteExpiredSessions`, `DueSessions`, `SetRefreshed`, `PostponeRefresh`,
  `EndSession`. Tests: the ticking under `synctest`; every outcome against the fake provider, with
  the changed role applied at the next request; an outage then recovery; the database down; a
  session that fell due while the server was down, refreshed by the round at start. Checked by hand
  in the Compose setup: a manager made Admin on the fake provider's page was an Admin 33 s after the
  refresh fell due; a disabled account's session ended (AADSTS50057 in the log).
- **T2.5** CSRF token, `CrossOriginProtection`, `no-store` and `nosniff` on `/api/` answers. The CSP
  and the frame ban are Caddy's (T12.1; agreed 2026-12-11). Done 2026-12-11: in the access check,
  between the session and the role, `POST`, `PUT`, `PATCH` and `DELETE` need Go's cross-origin check
  to pass (used as a check only: its own refusal is text) and `X-CSRF-Token` equal to the session's
  token (constant-time); otherwise 403 `csrf.invalid`. Sign-out (`x-role: none`, any session) does
  the same in its handler after the session check; a refusal keeps the session and its cookie. Every
  answer under `/api/` carries both headers; `/health` doesn't. Also here (agreed at review; no task
  had it): the `/api/` catch-all, 404 `notFound`, and 405 with `Allow` and no body for a path that
  exists with other methods. `admin.yaml`: `csrf.invalid`, `notFound`, the 403 of `signOut`, the
  headers and the catch-all in the conventions; the token header isn't declared per operation (the
  GUI adds it to every call). Tests: every token and origin case through stand-in operations and
  through sign-out, in the order session → CSRF → role; the headers on JSON, errors, redirects and
  the catch-all. Checked by hand in the Compose setup: sign-out without the token or from another
  site 403, with it 204; the catch-all and a wrong method answered as above.
- **T2.6** `GET /api/session`: user, role, CSRF token (the name the agreed API conventions use; was
  `GET /me`). Done 2026-12-11: `getSession` (`x-role: none`, any session) answers `Session`: `user`
  as an `EntityRef` (object ID, display name), `role` (`Role`: `manager`, `admin`; left out without
  a role, for the Not authorized page) and `csrfToken`; 401 `session.none` with the cookie cleared
  for no cookie, an unknown or an expired session; 503 `unavailable`. Tests: each account's answer, a
  refresh's role at the next ask, every 401 and the 503; the tests' browser takes its CSRF token from
  it, as the GUI will. Checked by hand in the Compose setup: the manager's and the no-role account's
  answers, and a sign-out with the token they gave.

**Acceptance** (all met 2026-12-11)
- Every path in SPEC §4.3 is covered by tests against the fake provider.
- A session survives a server restart.
- A real Entra sign-in works once P3 has passed. Checked 2026-12-11 on the development machine against
  the company tenant (the Compose setup with `server.json` pointed at Entra, the redirect address
  `http://localhost:8080/api/sign-in/callback`, a test client secret): an account in neither group
  got a session without a role; the Admin-group account got `admin`; moved to the Menu manager group,
  its forced refresh gave `manager` 27 s later; a server restart kept the session; disabled in Entra,
  its next refresh was refused (`invalid_grant`, AADSTS50057) and the session ended; signed in again,
  `DELETE /api/session` with the token from `GET /api/session` answered 204. A sign-in started at
  Microsoft's page instead of `/api/sign-in` was refused as `signIn.expired`, as designed.

### M3 — Franchises, stores and the history log (server)
- **T3.1** Name rules: NFC, case folding, length and characters. Unit tests (ß, Cyrillic, Ң/Ө/Ү,
  combining marks). The first field codes: `FieldError.code` becomes an enum (moved from M2, which
  validates no fields). Done 2026-12-12: `internal/names` (no database or API code): `Name` and
  `Description` clean (NFC, trim, spaces collapsed in names; bytes that aren't UTF-8 become U+FFFD)
  and answer every problem; `Key` folds as the canonical caseless match does (NFD, full case
  folding, NFC), without the Turkic rule. The characters and cleaning agreed at review are in SPEC
  §5.1. `admin.yaml`: `FieldErrorCode` (`required`; `tooLong` with `max`; `invalidCharacter` with
  `character` as `U+200B`) and `validation` (422) in `ErrorCode`, which no endpoint answers before
  T3.4. Tests: ß/ẞ/SS, Cyrillic and Ң/Ө/Ү, final sigma, a digraph's three cases, precomposed and
  decomposed, the dotless i kept apart, lengths in code points at and past each limit, every refused
  class, the joiner, trimming and collapsing, descriptions' line breaks; the codes against
  `admin.yaml`'s list.
- **T3.2** Schema and sqlc for franchises and stores, with `name_key` partial unique indexes, `revision`
  and UUIDv7. Done 2026-12-12 (schema reviewed the same day): migration `00002_franchises_stores`.
  Plain unique indexes `franchises (name_key)` and `stores (franchise_id, name_key)`, since archived
  ones count; `status` as text with a check; no description is NULL; length checks as a backstop in
  characters; the store's foreign key without cascade, since deletion goes through code that logs
  each store; no times (the history log has them). **The franchise's required menu plan comes in
  T5.7**: its migration creates the default menu plan and points every franchise at it (agreed at
  review; SPEC §5.2's outcome holds, only the order differs). Queries: create, get and lock (`FOR
  UPDATE`) for each table; the operations' queries come with T3.4 and T3.5. Database tests: the rows
  as created; names clashing across case, within a franchise for stores, archived ones too; each
  check; the foreign key both ways; concurrent inserts (a waiting second insert fails when the first
  commits; of eight racers, one wins), which meets M3's concurrency criterion.
- **T3.3** History log: table with the UPDATE/DELETE trigger, a writer used inside transactions,
  snapshots, `caused_by`, and id resolution for display (live, renamed since, deleted). Decide here
  whether current user names need a table of users seen at sign-in (SPEC §16). Done 2026-12-12
  (reviewed the same day; SPEC §5.12, §8.3, §8.5, §15.1): migration `00003_users_history`. A `users`
  table (object ID, name, last seen), filled from the existing sessions; sessions refer to it and
  lost their copy of the name; sign-in and refresh save the user with the session in one
  transaction. The `history` table: filter columns, `details`, JSON old/new values, the System as no
  user, a folded name for search, `caused_by` referring to the log, the paired-column checks; a
  trigger refuses UPDATE, DELETE and TRUNCATE. `internal/history`: every §8.2 action, `Write` inside
  the caller's transaction answering the id for cascades, and `Lookup`/`Resolve` for franchises,
  stores and users. Tests: the trigger (M3's criterion), the checks, an entry and its cascade
  rolled back together, the values' JSON, resolution (live, renamed since, deleted, a renamed user,
  a user not found), the actions against SPEC §8.2, the migration's users from sessions and the
  sessions' key, a refresh bringing a renamed user's name. Checked in the Compose setup: migrations
  2 and 3 applied to the existing database.
- **T3.4** Franchise operations (create, rename, description, archive with warning, un-archive,
  delete). Op-reference tests: permission, precondition, history entries. Done 2026-12-14 (design
  reviewed the same day; SPEC §4.4, §12.1, §14.3, §15.1): `admin.yaml` gains the list (paged, by name in
  ICU's root collation, name search, "show archived"), get, create, edit (`PATCH`), archive,
  un-archive and delete, the `Franchise` schema with its store counts (for the archive warning and
  the Delete tooltip), and the codes `revision.conflict`, `entity.archived`, `entity.active`,
  `name.taken` (with the holder) and `delete.blocked` (with counts); `notFound` also means no such
  entity. Handlers refuse by returning a refusal as their error, so every operation answers refusals
  the same way. A database that doesn't answer is 503; a statement it refuses is a fault (500). Each
  change locks the franchise, then checks its revision and state; delete then locks its stores and
  deletes each with its `deleted` entry, caused by the franchise's. Name clashes are left to the
  unique index, so racing requests can't both get a name. The menu plan waits for T5.7, rename's TV
  events for M7, Created / Last changed for T3.7. Tests: each operation's permission, preconditions
  in order, entries and revisions; invalid fields together; the list's order, paging, search (`%`
  and `_` as typed) and counts; eight racers for one name; the database down.
- **T3.5** Store operations, including move with rename and un-archive under an archived parent. Rules
  that involve TVs are completed in M7.
- **T3.6** Optimistic locking: a stale revision gives the "changed by someone else" code. Checks across
  rows lock the rows they depend on in the same transaction (SPEC §14.3); database tests run each such
  pair of operations concurrently (e.g. delete a slot / assign a TV to it) and expect the rule to hold.
- **T3.7** History queries: per entity (with the "include children" toggle) and global, with filters and
  name search over snapshots.

**Acceptance**
- The op-reference rows for franchises and stores pass, except their TV effects, which are listed as
  pending.
- The history trigger refuses changes.
- Name uniqueness holds under concurrent inserts (a database test).

### M4 — GUI foundation
- **T4.1** `web/`: Vite, TypeScript strict, Mantine, React Router, TanStack Query, the generated
  client with CSRF and conflict middleware. Dev server proxying `/api` to the admin listener.
- **T4.2** Shell: top bar, sidebar, user menu; login page; Not authorized page.
- **T4.3** i18n: i18next with en/ru/ky files and the language selector (SPEC §12.14). A CI check that
  all keys and server message codes exist in every language. Texts per Q4.
- **T4.4** Franchise and store pages: lists, detail pages, create, edit, move, archive and delete
  dialogs with their warnings.
- **T4.5** History tab and global History page.
- **T4.6** Playwright: sign in with the fake provider, create, rename and move a store, see the history;
  switching language keeps form input.

**Acceptance**
- A manager can do every franchise and store operation in the GUI in all three languages.
- Playwright runs in CI.

### M5 — Image-slots and placeholders (server + GUI)
- **T5.1** Upload checks: size cap, dimensions and CMYK from the header, our own EXIF-rotation and
  animated-PNG parser. Unit tests with crafted files.
- **T5.2** File storage: temporary file, SHA-256, rename into place, UUID names. Thumbnails (JPEG,
  transparency on black).
- **T5.3** Slots: create with the 1080p image, rename, description, upload, replace and remove sizes,
  version register, rollback, move, archive, un-archive, delete (blocking by TVs completed in M7).
  Op-reference tests.
- **T5.4** Placeholder sets: upload, replace, remove a size or the whole set (empty-set version),
  rollback, including restoring a removed set.
- **T5.5** Size-class selection (SPEC §7.5) as a pure function, unit-tested against the spec's examples.
- **T5.6** GUI: slot list and detail pages (Images, Versions, History tabs), drag-and-drop with browser
  pre-checks and upload progress, rollback and remove warnings, and the franchise's Placeholder tab.
  Versions that never went live (discarded, superseded while pending) are marked and can be rolled back
  to.
- **T5.7** Menu update plans (SPEC §5.11, §6.8):
  - the plan entity: name unique per kind, schedule (at once; one-off in the future; recurring with at
    least one weekday and one time), entered in the viewer's time zone, stored and executed in UTC; the
    default menu plan (starting as every day at 21:00 UTC; at once or recurring only, never deleted); plans on franchises (required;
    the column and its migration come here, every existing franchise pointed at the default plan,
    agreed at T3.2) and
    slots (optional); TVs have none;
  - live and pending versions of slots and placeholder sets (a new slot's first image, and a change
    that brings a placeholder set back while none of that orientation is live, i.e. the creating upload
    or a rollback restoring a removed set, go live at once); a plan as
    an internal event, inheritance worked out when it fires; all releases due at the same moment in one transaction, events after it;
  - the release job: every minute, catching up at start-up, a one-off plan that fired during an outage
    fires once; one-off plans deleted after running, their users moved to the default plan;
  - Release now and Discard pending; discards by archive and delete, a slot move keeping its pending
    images under the new path; plan changes, schedule edits and deletion with a replacement (pending
    changes follow; "at once" releases them);
  - history: `created`, `renamed`, `description_changed`, `schedule_changed`, `plan_changed`,
    `released`, `pending_discarded`, `deleted` (also by the System);
  - GUI: Update plans page (menu tab), plan pickers, pending state on slot pages and the Placeholder tab,
    the counts in the confirmation dialogs;
  - op-reference tests, including the Release now and Discard pending rows, and `synctest` tests of the
    release times (recurring, one-off, outage).

**Acceptance**
- Every rule of SPEC §7.2 is covered by crafted-file tests.
- The slot and placeholder op-reference rows pass, except their TV effects.
- Thumbnails survive slot deletion.

### M6 — PKI and TV registration (server + GUI + tvsim)
- **T6.1** `server/cmd/ca`: creates the root, both intermediates and the server certificate, plus test
  certificate sets. Built from P1.1, now with tests. A new server certificate gets a later "not before"
  than the last one it issued; the tool refuses otherwise (SPEC §13.1).
- **T6.2** TV listener TLS: optional client certificate, trusted intermediates (two during a
  replacement), record check → "unknown" / "revoked". Server certificate reload without restart.
  The dated TV intermediate files (SPEC §3.6, §9.1): every unexpired one trusted, the newest signs,
  the name's date checked against "not before"; refusing to start when a TV certificate in use was
  issued by a missing intermediate; the Dashboard's "old pair can be deleted" (with T11).
- **T6.3** `api/tv.yaml` (versioned): registration, request stream, time. Written and reviewed before
  the handlers.
- **T6.4** Registration endpoint, request stream (approved / dismissed, immediate outcome on reopen),
  Android ID rules, rate limit and stream cap, request expiry.
- **T6.5** Register (creates the TV record and signs the certificate), dismiss, un-dismiss. Certificate
  journal with replay at start-up.
- **T6.6** `server/cmd/tvsim`: registration and waiting for approval.
- **T6.7** GUI: Pending and Dismissed tabs; Register dialog with the orientation picker, slot picker and
  mismatch warning.

**Acceptance**
- A `tvsim` TV registers through the GUI and receives a working certificate.
- Restoring an older database and replaying the journal neither revives a revoked certificate nor
  loses a renewal (a test).
- Rate limits answer as specified.

### M7 — TV operations and protocol (server + tvsim)
- **T7.1** `api/tv.yaml`: main stream, events, re-check, menu and placeholder downloads, reports,
  renewal, APK. This becomes the contract M9 builds against.
- **T7.2** SSE hub: connections by TV and fingerprint, heartbeats, events after commit, closing on
  revocation, re-key and expiry; online/offline and last seen; dead connections found by HTTP/2 pings
  (SPEC §14.2, as in the PoC). A writer goroutine per connection with a
  bounded buffer (full → disconnect); a new connection replaces the TV's old one (SPEC §14.2). Tested
  with the race detector and `tvsim` (a TV that stops reading must not delay others).
- **T7.3** Re-check; conditional downloads (304, ETag, refused, "none"); reports (display resolution,
  display path with its reason, home app, permissions, screen state with its durations, app version, an
  update waiting for confirmation) compared on the server. Connection gaps (SPEC §10.7): each gap's
  cause (powered off, app restarted, standby, disconnected while on) and the screen-on time without a
  connection, worked out from the first re-check after it; kept at least a week; `synctest` tests for
  every cause.
- **T7.4** TV operations: rename, description, move, rotation (same and other orientation), language,
  assign and unassign, archive, un-archive, revoke, delete (archived and expired), re-key / Replace
  certificate (disabled while connected), display path setting (Admins; `display_path_changed`, sent
  with the display info), launcher mode (Admins; `launcher_mode_changed`, sent with the display info;
  switching it off also on archived TVs), both also set at registration. A move within the franchise
  keeps the slot unless changed; to another franchise it unassigns it (SPEC §6.5). Slot changes take effect at once (TVs have no menu plan); a newly assigned
  slot is served at its live version, and its pending version reaches the TV only at the slot's
  release. Op-reference tests **with events**, including events sent when a slot's or placeholder set's
  pending version is released.
- **T7.5** The TV effects left pending in M3 and M5: store archive cascade, moves unassigning slots, slot
  delete blocked by active TVs, placeholder events.
- **T7.6** Renewal (pending renewal, replacement after first use, lost replies), the expiry scheduler,
  automatic deletion of revoked records, the time endpoint.
- **T7.7** `tvsim` completed: SSE, re-check, downloads, reports (including display resolution and display
  path, and the screen state with its durations), renewal; simulated standby, power-off, app restarts
  and network drops while on, so every gap cause appears. Also runs N TVs at once, and has the mode that drops connections at random (rules for the plan, at the top).

**Acceptance**
- Every op-reference row passes, history and events included.
- `tvsim` follows every server change.
- 300 simulated TVs reconnect after a server restart without errors (local load test).
- With connections dropped at random (mid-stream, mid-download, during registration and renewal),
  every simulated TV ends in the server's state, with no half-done change on either side.

### M8 — TV pages in the GUI
- **T8.1** TV list with filters and inactive states.
- **T8.2** TV detail: display, serving info, device, permissions, re-key box, history. Display resolution
  and display path (reported); the Admins' display path setting (automatic / normal view). Edit dialog
  with the store-change rule (slot picker always shown, the current slot preselected within the
  franchise) and the orientation rules; a slot change takes effect at once. The Register dialog's Admin
  fields: display path setting and launcher mode. An update waiting for confirmation, the last
  connection gap and the screen-on time without a connection on the detail page.
- **T8.3** Slot pages completed: TVs tab, fallback warnings.
- **T8.4** Playwright with `tvsim`: register, assign, change rotation, archive, revoke.

**Acceptance**
- Every TV operation is possible in the GUI.
- The shown state matches what `tvsim` reports.

### M9 — TV app
Starts once T7.1 is written down; uses `tvsim` and the server to check itself.
- **T9.1** `tv/` project: Compose, the state machine with every row of SPEC §11.5 as JVM tests. The
  state machine runs in one actor coroutine; slow work reports back as messages; newer instructions
  cancel older ones; atomic file writes (SPEC §14.5). JVM tests feed inputs in awkward orders (e.g.
  "archived" while a download finishes).
- **T9.2** Keys, certificate request, key manager, trust manager. Built from P1.2, now with JVM tests
  against the CA tool's test certificates and emulator tests. The trust manager also refuses a server
  certificate older than the newest one accepted (persisted, forward only, kept through wipes; SPEC
  §9.3).
- **T9.3** Registration screens: code, Android ID, Register button, "Registration rejected".
- **T9.4** Main connection: SSE, backoff and jitter, the network-back reconnect (SPEC §10.5), time endpoint, re-check, conditional downloads into
  temporary files with hash checks, DataStore state, wiping. The download jitter only while a picture
  is on screen, none after "assignment changed" or "TV un-archived"; the extra re-checks of SPEC §10.7
  (screen back in front, own display path switch, an update starting to wait, a display change).
- **T9.5** Display: rotation, fitting, the overlay, the text fallback, decision order (SPEC §11.6),
  per-TV language (en/ru/ky). Prepared pictures through the video layer (SPEC §11.7), built from P5:
  drawing at the display size, encoding in the background while the current picture stays up, the
  flash-free switch on the same decoder, persisted results shown at once on every start, preparing again
  on a rotation change, padding for sizes the encoder refuses, the normal-view fallback (also for a single
  picture that fails to prepare), no preparing at all where the interface already runs at the display
  size, the Admin's display path setting, and the display path with its reason in the reports.
- **T9.6** Foreground service, boot start, screen on/off, the 15-minute return, reports (the screen state
  also with every re-check, with the time since boot, since the app started and since the last screen
  change, SPEC §10.7). Launcher mode (SPEC §11.3): the home entry point following the persisted
  launcher mode at every start and display info change (off without display info, so every wipe
  switches it off), the home app report; the home app selection opened by itself once right after
  registration when launcher mode is on, before the installation that follows registration (T10.4),
  otherwise never by itself; the setup window (SPEC §11.12): in memory only, closed by the
  installation starting, 10 minutes or any app restart. The staff screen (SPEC §11.7): long press of OK, Back or 30 s
  closes it; Install update, Set as home app (the home-role dialog where the TV has one, otherwise the
  home app settings), the read-only status, TV settings; drawn upright for the TV's rotation with the
  arrow keys following the drawn screen; the "Setup unfinished" note.
  Nothing blocks the main thread while the menu comes up, nor at any other time (SPEC §11.1, "never
  sluggish"): a main-thread watchdog like the PoC's logs every stall over 0.5 s in test builds. Built from P2.
- **T9.7** Renewal and expiry by server time; revocation; "unknown".
- **T9.8** Manual checklist (SPEC §14.7) on every TV model.
- **T9.9** Staging (SPEC §14.6), needed for the week-long store run below: its own host, hostnames and
  private CA (root and server intermediate keys on your machine), one more redirect address and its
  own client secret in the Entra registration, disposable test data (with a reset procedure);
  deployed by hand with Docker Compose until T12.2's workflow exists. The staging app build: its own
  package name, the label "Online TV Menu STAGING" and the on-screen marker (SPEC §11.7), signed
  with the staging key. **The setup guide's first version** is written while doing this (SPEC §13.5),
  so setting up staging is its first test; T12.3 finishes it for production.

**Acceptance**
- The JVM and emulator tests pass in CI.
- The manual checklist passes on every model.
- Every TV model runs for a week **in a store**, all at the same time, against staging (T9.9) over
  the route production will use (the public TV port or the company VPN, SPEC §3.3), without
  intervention, through the nightly maintenance, switched on and off as the store does. Measured by
  the server's connection gaps (SPEC §10.7):
  - connected at least **99 % of the time its screen is on** (screen-on time without a connection at
    most 1 % of the screen-on time);
  - back within **1 minute** of every wake;
  - back within **10 minutes** of every nightly reboot, for the TVs that are on at the time (P2: the
    second model needed 6 minutes, all of it rejoining the Wi-Fi);
  - every gap has a cause, and every "disconnected while on" gap is explained;
  - if the store switches its TVs off at night, at least one TV of each model is left on for some of
    the nights, so the nightly reboot is seen.
  (The criteria of the dropped P4, revised 2026-12-08: the P2 models drop the Wi-Fi in standby, so
  "99 % of the time" would fail any TV switched off at night.)
- Network drops at any moment (during a download, a picture's preparation, a renewal, an APK download)
  leave the last good picture on screen, and the TV recovers by itself when the network returns.
- After an app restart, the prepared picture is on screen at once, without encoding again.

### M10 — App updates
- **T10.1** Verify the Avast libraries (R7); otherwise switch to `apksigner`.
- **T10.2** APK upload: package name, signing key, higher version, ≤ 200 MB; history entry; event.
- **T10.3** GUI App updates page (versions, TV counts).
- **T10.4** TV: APK download with jitter and hash check (a dropped download is retried, never installed
  half-done), only an APK with the app's own package name installed (SPEC §9.14), automatic silent
  installation as soon as it is verified, restart after the update; the
  "Update available" note and OK only where Android insists on a confirmation, and the staff screen's
  Install update after a dismissed dialog; the waiting update reported (a re-check as soon as it starts
  waiting). Right after
  registration (SPEC §11.12): the available update downloaded at once, or else a one-time reinstall of
  the TV's own version if the server has it ("own version available" in the re-check, the APK endpoint
  serving that version) and Android doesn't already list the app as its own installer
  (`getInstallSourceInfo`), skipped otherwise; installed once the app's screen is back in front (with
  launcher mode on, after the home app selection, T9.6), within the setup window; Android's dialog
  opens by itself.
- **T10.6** App update plans (SPEC §11.12, §6.8):
  - admin-only plans with the default app plan (starting as every day at 21:00 UTC), required on every
    TV; set in the Register dialog, TV edit, and for several TVs at once from the TV list; an app plan
    column and filter in the TV list;
  - released at once, whatever the schedule: an upload while a plan has released nothing yet, and
    Release now (Admins); the plan's page lists its released versions and offers the released one for
    download, to set TVs up with (SPEC §11.12, §12.15);
  - a version uploaded at time U is released on a plan at its first release time after U; each plan
    records what it releases and when (SPEC §5.11), a new plan starting where the default app plan is;
    every release logged as `released` on the plan; the time a TV joined its plan kept; a TV joining
    a plan later gets the versions already released on it at once ("app update available" on every
    operation that changes a TV's latest released version: plan change, deletion with a replacement,
    a one-off plan's TVs moved to the default plan, schedule edited to "at once"); one-off app plans
    fire once, also after an outage;
  - archived TVs receive updates too; their app plan can't be changed while archived;
  - the latest version released per TV, the re-check's "update available: yes / no" (the server
    compares with the reported version), the release job sending "app update available";
  - GUI: the App plans tab of the Update plans page (Admins only); release counts on the App updates
    page; Needs attention counted from the later of the release and the TV joining its plan, active
    TVs only.
- **T10.5** Release checklist for hand signing (R10): download CI's unsigned production APK, check it
  with `gh attestation verify`, sign it on the offline machine, upload it (SPEC §11.15).

**Acceptance**
- An update from version n to n+1 installs on every TV model.
- A wrongly signed or lower-version APK is refused.

### M11 — Dashboard
- **T11.1** Summary cards and the offline list.
- **T11.2** Every Needs attention rule (SPEC §12.3) as a tested query, including certificate, CA and
  Entra-credential expiry, and active TVs reporting normal view because something failed while set to
  automatic (not because the interface already runs at the display size), active TVs in launcher
  mode that aren't the home app, active TVs with an update waiting for confirmation, and active TVs
  with more than 15 minutes of screen-on time without a connection in the last 24 hours.
- **T11.3** Recent activity; refresh every 30 s; franchise filter.

**Acceptance**
- Each Needs attention rule has a test that makes it appear and disappear.

### M12 — Production deployment
- **T12.1** Caddy image with the GUI (an allow-list `.dockerignore`, as in T1.5); Caddyfile (TLS-ALPN,
  HSTS, CSP with the frame ban (`frame-ancestors 'none'`, SPEC §4.4), `/api` proxy); the Caddy data
  mount. The proxy must pass the browser's `Host` on unchanged (Caddy's default): the server's
  cross-origin check compares `Origin` with it (T2.5); a test through Caddy shows a sign-out from the
  GUI's page passes.
- **T12.2** Release workflow (SPEC §14.1, §14.6), two tracks:
  - the system (server, GUI, `deploy/`), only when it changed since the last release (skipped when
    everything changed lies under `tv/`, `docs/`, `poc/` or in Markdown files): a pull request to
    `release` → images in GHCR tagged with the commit → deployed to staging; its merge → the next
    date-based version as Git tag → the same images, also tagged with the version, deployed to
    production;
  - the deploy script over SSH (forced command): takes a version or a commit ID, fetches `deploy/` at
    that commit, sets the image tag and the server's version in `.env`, waits for the health endpoint
    to report it; a manual run deploys an earlier version (rollback);
  - the app, when `tv/` changed: the staging APK signed with the staging key; the production APK
    unsigned from the release tag, with a build provenance record;
  - the GitHub environments `staging` and `production` with their keys and deployment values;
    `production` accepts only the `release` branch.
- **T12.3** The setup guide (SPEC §13.5), begun in T9.9, finished for production: the host-level parts
  the deploy doesn't touch (firewall, WireGuard, backup script and timer, the `deploy` user, NTP), the
  first APK upload, and the offline CA ceremony with `cmd/ca`; with the VPN variant
  if the deployment uses it (SPEC §3.3, §13.5: the TV port on the VPN interface only, start order or
  `DOCKER-USER` rule, MSS clamping, which DNS the TVs ask).
- **T12.4** Backups per O12 (needs your decision); a restore test.
- **T12.5** Load test with 300 `tvsim` TVs against staging (set up in T9.9), also with connections
  dropped at random and with all TVs losing the network at once and returning (as after the nightly
  maintenance).

**Acceptance**
- A fresh host is set up from the guide alone.
- A restore test succeeds.
- The load test passes on the target hardware.

### M13 — Pilot
- **T13.1** One store: its TVs set up with the first-time checklist (SPEC §11.14).
- **T13.2** Two weeks of operation; issues fixed; then rollout to the other stores.

**Acceptance**
- The pilot store runs two weeks with no manual intervention on the TVs, coming back by itself after
  every nightly network maintenance.
- Every TV in the pilot shows its menu through the video layer, or its fallback is explained (R14).

---

## 5. First implementation task

1. **T0.1** (minutes): line endings, ignore rules and README, so the first code commit is clean.
2. **P0, inspect the TV sample**: it decides whether the spec's Android 11 minimum and the Keystore
   assumption hold for the off-brand hardware. Without adb it runs inside the P1.2 app (changed
   2026-12-04).
3. **P1.1, the Go side of the mutual-TLS PoC.** It tests the riskiest assumption, needs no hardware or
   accounts, and P1.2 on the TV needs it as its counterpart. Done when the Go test clients show:
   - no certificate: only the registration and time endpoints work;
   - valid certificate: accepted;
   - expired certificate: rejected in the handshake;
   - certificate from the wrong intermediate: rejected;
   - "unknown" and "revoked": answered explicitly;
   - SSE heartbeats: arrive every 30 s.

P1.1 was done first (2026-12-04); P0 then runs with P1.2.

---

## 6. Questions

### Answered (2026-12-04)
| # | Question | Answer | Consequence |
|---|---|---|---|
| Q1 | Entra ID P1 or P2? | **P1** | R6 resolved; SPEC §4.1 |
| Q2 | TV models? | **Chinese off-brand TVs; a sample is available** | P0 added; R1 and R4 more likely; R11 added; SPEC §1.3 |
| Q3 | Staging host and a store for the field test? | **No** | P4 deferred; P3 runs locally. Changed 2026-12-06: the store networks are your own, R5 resolved, P4 dropped (M9's week-long run moves into a store). **Revised 2026-12-09**: staging is a deployment of its own (SPEC §14.6), set up in T9.9 before M9's store run |
| Q4 | Russian and Kyrgyz texts? | **Claude drafts, a native speaker reviews** | SPEC §11.13 |
| Q5 | Slim `CLAUDE.md`? | **Yes** | Done: `CLAUDE.md` is a working guide; SPEC is the only full record |
| Q7 | Defaults in §1.3? | **Yes** | Recorded in SPEC §1.3, §5.1, §9.2, §12.1 |
| Q6 | GitHub owner; pull requests or direct commits? | **`miloradowicz/online-tv-menu`, private; direct commits to `main`** (single developer). **Revised 2026-12-08**: public; `dev` for direct commits, `release` only through pull requests (ruleset); PR → staging, merge → production | T0.2 done; SPEC §14.1 |

### Open
| # | Question | Why it matters |
|---|---|---|
| Q8 | What does the TV sample report as its Android version (Settings → About, or P0 finds out)? | Below Android 11 the spec's minimum conflicts with the hardware |
