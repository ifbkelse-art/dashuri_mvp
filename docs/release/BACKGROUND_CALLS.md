# Calls when the app goes to the background (checklist #27)

## Decision and what was built (3 Dec 2026)

The founder chose: **leaving the app during a call puts it on hold for up to
45 seconds** — the call stays in the notifications with the picture frozen and
the microphone muted. If the person does not return within 45 seconds, the
call is hung up and the bill is settled.

| Time | What happens | Billing |
|---|---|---|
| App leaves the foreground (Home, another app, screen locked) | The app mutes the mic and stops the camera (the other person sees a frozen picture and the "connection lost / billing paused" banner), tells the server `away = true` at once, and shows an Android notification "Call on hold" with a 45 s countdown. | Paused for both from that moment. |
| Back within 45 s (tap the notification or open the app) | The call screen reopens; mic and camera return to what the person had chosen; the notification goes. | Resumes. |
| Still away at 45 s | The server ends the call (`end_reason = participant_away`) on the next check-in or scheduler tick (at most about a minute later on an idle call) and settles it. The notification removes itself. Both summaries say "one of you left the app for more than 45 seconds. Time away wasn't charged." | Only the time both were present is charged. |
| App killed, or the away check-in never reached the server (network lost) | Unchanged: billing pauses after 15 s without check-ins and the call ends after 90 s with nobody live. | Same. |

The 45 s is enforced by the **server** (`calls.AwayTimeout`, column
`calls.participant_presence.away_since`, migration `20261207000300`), because
Android may freeze a background app. Older app builds never send `away` and
keep the old behaviour.

Code: `backend/internal/modules/calls/presence.go` (`AwayExpired`,
`HeartbeatEvents`), `settle.go` (`evaluate`); app `CallBloc._onLifecycle`,
port `CallHoldNotice`, adapter
`apps/mobile/lib/app/platform/call_hold_notifications.dart`
(`flutter_local_notifications` 22.3.3, core library desugaring on).

Tests: Go unit (`TestHeartbeatAway`, `TestAwayExpired`), integration
(`TestBackgroundAwayEndsTheCallAfter45Seconds`: 18 s away then back, then 45 s
away ends the call, 44 s billed), Flutter bloc tests (mute/camera/notify,
restore, mic kept muted if the person had muted it, notification removed when
the call ends). **Not yet tested on a phone.**

---

The analysis below was written before the decision.

Written 3 Dec 2026. This comes from reading the code (app, Android manifest, server billing rules). Nothing was tested on a phone.

## What happens today

The first release removed the Stream SDK's Android **foreground service**. Play asks for a declaration and a demo video for each foreground-service type, so leaving it out kept the first review simple (comment in `apps/mobile/android/app/src/main/AndroidManifest.xml`). Without it, Android stops a background app using the camera, and on Android 11+ the microphone. After a short while it also freezes the app.

So if either person leaves the app during a call (presses Home, switches to another app, or locks the screen):

| Time | What happens | Billing |
|---|---|---|
| Right away | Their camera, and usually their microphone, stops. The other person sees a frozen picture. | **Host leaves:** the customer is not charged; the host's app reports its camera off. **Customer leaves:** billing continues while the app still checks in, a few seconds at most. |
| After 15 s without check-ins | The server marks that person away, and the call pauses (V07 "Connection lost / billing is paused" for the other person). | Paused for both. Gaps of 10 s or more are never billed. |
| After 90 s with nobody live | The server ends the call ("timeout") and settles it. | Only connected time is charged. |
| They come back before that | The app reopens the call screen (`ActiveCallResumeBinding`), and the call carries on. | Billing resumes. |

**Billing is safe:** nobody pays for time when the other person isn't there. The problem is the experience: a customer who checks a message for a minute can lose the call, and talking with the screen off isn't possible.

## Options

| | What | Effort | Play impact | Effect |
|---|---|---|---|---|
| **A** | Tell people. One line on the call screen: "Keep Dashuri open. If you leave the app, the call pauses and ends after 90 seconds." | Hours | None | Sets expectations. The behaviour stays the same. |
| **B** | **Picture-in-picture on Android.** Pressing Home shrinks the call into a small floating window instead of hiding it. The app stays visible, so camera and microphone keep working. Stream 1.8.0 has this built in (`android_pip_manager.dart`); it needs `supportsPictureInPicture` on the activity and a small hook in our call screen. | 1–2 days plus device testing | **No foreground-service declaration needed** | Covers checking another app. Locking the screen still pauses the call. |
| **C** | Bring back the foreground service (camera, microphone and phone-call types) with an ongoing "Call in progress" notification. | About 1 day of code, plus Play declarations with a demo video | New declarations, so review takes longer and carries some risk | Audio, and usually video, continues in the background and with the screen off. |

## Recommendation

1. **Before production (with build 14): A.** No risk, and no Play paperwork.
2. **Right after launch: B.** It covers the common case without new Play declarations.
3. **Later, only if testers ask to talk with the screen off: C.** Do it as a separate release so a declaration problem can't block other updates.

Superseded by the decision at the top (founder, 3 Dec 2026). Picture-in-picture (B) can still be added later.
