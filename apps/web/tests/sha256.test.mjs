import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import test from "node:test";
import { sha256Hex } from "../src/lib/sha256.ts";

const ref = (t) => createHash("sha256").update(t, "utf8").digest("hex");

test("vetores conhecidos", () => {
  assert.equal(sha256Hex(""), "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
  assert.equal(sha256Hex("abc"), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
});

test("bordas do preenchimento e conteúdo em UTF-8, iguais ao node:crypto", () => {
  for (const n of [55, 56, 63, 64, 65, 119, 120, 128]) assert.equal(sha256Hex("a".repeat(n)), ref("a".repeat(n)), `${n} bytes`);
  for (const t of ["ação", "日本語 🚀", "linha\r\nnova"]) assert.equal(sha256Hex(t), ref(t), t);
  const mb = "0123456789abcdef".repeat(65536);
  assert.equal(sha256Hex(mb), ref(mb));
});
