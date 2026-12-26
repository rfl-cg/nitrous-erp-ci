import assert from "node:assert/strict";
import test from "node:test";
import { ehIOS } from "../src/lib/ios.ts";

// sobras-55: o campo extra numérico troca o teclado no iPhone e no iPad (o decimal deles não tem «-»).
const com = (navigator, fn) => {
  const antes = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  Object.defineProperty(globalThis, "navigator", { value: navigator, configurable: true });
  try {
    return fn();
  } finally {
    Object.defineProperty(globalThis, "navigator", antes);
  }
};

test("iPhone e iPad (também o que se apresenta como Mac) são iOS; Android e computador não", () => {
  const ios = (userAgent, platform = "", maxTouchPoints = 0) => com({ userAgent, platform, maxTouchPoints }, ehIOS);
  assert.equal(ios("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)"), true);
  assert.equal(ios("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", "MacIntel", 5), true);
  assert.equal(ios("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", "MacIntel", 0), false);
  assert.equal(ios("Mozilla/5.0 (Linux; Android 15)", "Linux armv8l", 5), false);
});
