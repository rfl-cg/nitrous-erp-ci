import assert from "node:assert/strict";
import test from "node:test";
import { novoId } from "../src/lib/id.ts";

const V4 = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

test("novoId devolve UUID v4 e 1000 ids sem repetição", () => {
  const vistos = new Set();
  for (let i = 0; i < 1000; i++) {
    const id = novoId();
    assert.match(id, V4);
    vistos.add(id);
  }
  assert.equal(vistos.size, 1000);
});

test("sem crypto.randomUUID ainda devolve UUID v4 único (getRandomValues)", () => {
  const original = globalThis.crypto.randomUUID;
  const bytes = globalThis.crypto;
  Object.defineProperty(bytes, "randomUUID", { value: undefined, configurable: true });
  try {
    const vistos = new Set();
    for (let i = 0; i < 1000; i++) {
      const id = novoId();
      assert.match(id, V4);
      vistos.add(id);
    }
    assert.equal(vistos.size, 1000);
  } finally {
    Object.defineProperty(bytes, "randomUUID", { value: original, configurable: true });
  }
});
