import assert from "node:assert/strict";
import test from "node:test";

import { ApiError } from "@nitrous/api-client";
import { lerRetryAfter } from "../src/lib/retry-after.ts";
import { esperaDe } from "../src/lib/espera-codigo.ts";

const agora = Date.parse("2026-12-04T12:00:00Z");

test("lerRetryAfter: segundos, data HTTP, vazio, lixo, negativo e teto", () => {
  assert.equal(lerRetryAfter("7"), 7);
  assert.equal(lerRetryAfter(" 7 "), 7);
  assert.equal(lerRetryAfter("Fri, 04 Dec 2026 12:00:04 GMT", {}, agora), 4);
  assert.equal(lerRetryAfter("Fri, 04 Dec 2026 11:00:00 GMT", {}, agora), 0);
  for (const v of ["", "   ", null, undefined]) assert.equal(lerRetryAfter(v, { padrao: 60 }), 60);
  assert.equal(lerRetryAfter("abc", { padrao: 2 }), 2);
  assert.equal(lerRetryAfter("-5", { padrao: 2 }), 0); // negativo nunca espera
  assert.equal(lerRetryAfter("Fri, 04 Dec 2026 13:00:00 GMT", { max: 10 }, agora), 10);
  assert.equal(lerRetryAfter("120", { max: 10 }), 10);
  assert.equal(lerRetryAfter("120"), 120);
});

test("ApiError guarda Retry-After sem teto; sem cabeçalho fica indefinido", () => {
  assert.equal(new ApiError(429, {}, "900").retryAfterS, 900);
  assert.equal(new ApiError(429, {}, "").retryAfterS, undefined);
  assert.equal(new ApiError(429, {}, "lixo").retryAfterS, undefined);
  assert.equal(new ApiError(429, {}).retryAfterS, undefined);
});

test("esperaDe da tela de código: cabeçalho, teto de 600 s e reserva de 60 s", () => {
  assert.equal(esperaDe(new ApiError(429, {}, "7")), 7);
  assert.equal(esperaDe(new ApiError(429, {}, "5000")), 600);
  assert.equal(esperaDe(new ApiError(429, {})), 60);
  assert.equal(esperaDe(new ApiError(500, {}, "7")), 0);
  assert.equal(esperaDe(new Error("x")), 0);
});

test("lerRetryAfter (ROB-46): número que não é inteiro nem data HTTP vale o padrão", () => {
  for (const v of ["1.5", "+3", "1e3", "2026-12-04"]) assert.equal(lerRetryAfter(v, { padrao: 9 }, agora), 9, v);
  assert.equal(lerRetryAfter("-12", { padrao: 9 }), 0);
  assert.equal(new ApiError(429, {}, "1.5").retryAfterS, undefined);
});
