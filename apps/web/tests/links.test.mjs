import assert from "node:assert/strict";
import test from "node:test";
import { linkWeb } from "../src/lib/links.ts";

// SEG-34: só http(s) absoluto, com servidor e sem usuário, vira href.
test("aceita http e https (inclusive em maiúsculas), devolvendo o texto como veio", () => {
  assert.equal(linkWeb("https://a.com/x"), "https://a.com/x");
  assert.equal(linkWeb("http://a.com"), "http://a.com");
  assert.equal(linkWeb("HTTPS://A.COM"), "HTTPS://A.COM");
  assert.equal(linkWeb("https://produto.mercadolivre.com.br/MLB-1?a=1#b"), "https://produto.mercadolivre.com.br/MLB-1?a=1#b");
});

test("recusa esquemas perigosos", () => {
  assert.equal(linkWeb("javascript:alert(1)"), undefined);
  assert.equal(linkWeb("JaVaScRiPt:alert(1)"), undefined);
  assert.equal(linkWeb("data:text/html,<script>alert(1)</script>"), undefined);
  assert.equal(linkWeb("vbscript:x"), undefined);
  assert.equal(linkWeb("blob:https://a.com/1"), undefined);
  assert.equal(linkWeb("ftp://a.com/x"), undefined);
});

test("recusa o que não é endereço absoluto", () => {
  assert.equal(linkWeb("//a.com"), undefined);
  assert.equal(linkWeb("/produto/1"), undefined);
  assert.equal(linkWeb("a.com/x"), undefined);
  assert.equal(linkWeb("https:"), undefined);
  assert.equal(linkWeb("https://"), undefined);
});

test("recusa vazio, nulo e indefinido", () => {
  assert.equal(linkWeb(""), undefined);
  assert.equal(linkWeb(null), undefined);
  assert.equal(linkWeb(undefined), undefined);
});

test("recusa usuário e senha no endereço", () => {
  assert.equal(linkWeb("https://u:p@a.com"), undefined);
  assert.equal(linkWeb("https://u@a.com"), undefined);
});
