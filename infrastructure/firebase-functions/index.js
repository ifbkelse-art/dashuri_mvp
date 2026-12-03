// Firebase Auth blocking function: the hard daily SMS limit (checklist #17).
//
// Firebase runs beforeSmsSent before every sign-in SMS. It asks the API
// (POST /internal/auth/before-sms, authenticated with this function's Google
// identity token) and refuses the SMS when the number has used today's codes.
// See docs/auth/PHONE_OTP.md, "Hard limit".
"use strict";

const { beforeSmsSent, HttpsError } = require("firebase-functions/v2/identity");
const { defineString } = require("firebase-functions/params");
const logger = require("firebase-functions/logger");
const { GoogleAuth } = require("google-auth-library");
const { decide, DECISION } = require("./hook");

// Per project, in .env.<project id> (dashuri-dev / dashuri-prod).
const API_URL = defineString("DASHURI_API_URL");
const HOOK_SERVICE_ACCOUNT = defineString("SMS_HOOK_SERVICE_ACCOUNT");

const auth = new GoogleAuth();
let client; // ID-token client, audience = the API URL

async function callApi(phone) {
  const base = API_URL.value();
  client ??= await auth.getIdTokenClient(base);
  const res = await client.request({
    url: `${base}/internal/auth/before-sms`,
    method: "POST",
    data: { phone },
    timeout: 4000, // Firebase allows 7 s in total
    validateStatus: () => true,
  });
  return res.status;
}

exports.beforesmssent = beforeSmsSent(
  {
    region: "asia-south1",
    memory: "256MiB",
    timeoutSeconds: 7,
    serviceAccount: HOOK_SERVICE_ACCOUNT,
  },
  async (event) => {
    const phone = event.additionalUserInfo?.phoneNumber;
    const decision = await decide({ phone, smsType: event.smsType, callApi, log: logger });
    if (decision === DECISION.REFUSE) {
      throw new HttpsError(
        "resource-exhausted",
        "This number has used today's sign-in codes. Try again tomorrow.",
      );
    }
  },
);
