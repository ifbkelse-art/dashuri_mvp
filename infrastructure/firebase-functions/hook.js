// Decision logic, kept apart from Firebase so it can be unit-tested.
//
// Called before Firebase sends a sign-in SMS. Asks the Dashuri API to count
// the SMS against the number's daily limit:
//   204          → send
//   429          → refuse ("resource-exhausted"; the app shows the daily-limit message)
//   anything else, a timeout or a network error → send anyway (fail open)
//                  and log an error, so an API problem never blocks every
//                  sign-in. Firebase's project-wide daily SMS cap still applies.
"use strict";

const DECISION = Object.freeze({ SEND: "send", REFUSE: "refuse" });

async function decide({ phone, smsType, callApi, log }) {
  // Only sign-in codes are limited (Dashuri has no multi-factor SMS).
  if (smsType && smsType !== "SIGN_IN_OR_SIGN_UP") return DECISION.SEND;
  if (!phone) {
    log.error("before-sms: no phone number in the event; sending");
    return DECISION.SEND;
  }
  let status;
  try {
    status = await callApi(phone);
  } catch (err) {
    log.error("before-sms: API call failed; sending (fail open)", { err: String(err) });
    return DECISION.SEND;
  }
  if (status === 204) return DECISION.SEND;
  if (status === 429) return DECISION.REFUSE;
  log.error("before-sms: unexpected API status; sending (fail open)", { status });
  return DECISION.SEND;
}

module.exports = { decide, DECISION };
