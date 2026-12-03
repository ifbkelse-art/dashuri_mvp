"use strict";
const test = require("node:test");
const assert = require("node:assert");
const { decide, DECISION } = require("./hook");

const quiet = { error() {} };
const api = (status) => async () => status;

test("204 sends, 429 refuses", async () => {
  assert.equal(await decide({ phone: "+919876543210", smsType: "SIGN_IN_OR_SIGN_UP", callApi: api(204), log: quiet }), DECISION.SEND);
  assert.equal(await decide({ phone: "+919876543210", smsType: "SIGN_IN_OR_SIGN_UP", callApi: api(429), log: quiet }), DECISION.REFUSE);
});

test("fails open on errors, timeouts and odd statuses", async () => {
  for (const status of [401, 404, 500, 503]) {
    assert.equal(await decide({ phone: "+919876543210", callApi: api(status), log: quiet }), DECISION.SEND);
  }
  const boom = async () => { throw new Error("timeout"); };
  assert.equal(await decide({ phone: "+919876543210", callApi: boom, log: quiet }), DECISION.SEND);
});

test("only sign-in SMS are limited; no phone sends", async () => {
  let called = false;
  const spy = async () => { called = true; return 429; };
  assert.equal(await decide({ phone: "+919876543210", smsType: "MULTI_FACTOR_SIGN_IN", callApi: spy, log: quiet }), DECISION.SEND);
  assert.equal(called, false);
  assert.equal(await decide({ phone: undefined, callApi: spy, log: quiet }), DECISION.SEND);
});
