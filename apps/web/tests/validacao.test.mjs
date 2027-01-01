import assert from "node:assert/strict";
import test from "node:test";
import { dataIsoValida, emailValido, extrairEmail } from "../src/lib/validacao.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

// DUP-161: a tabela abaixo é a de api/internal/platform/texto/email_test.go (TestEmailValido), mais os casos que as três
// cópias antigas da web decidiam de jeitos diferentes. Mudou um lado, mude o outro: os dois têm de concordar.
// Fora da tabela, de propósito: o domínio literal «a@[1.2.3.4]» (o Go aceita; nenhuma tela do produto o usa).
const longo = "a".repeat(255 - "@b.com".length) + "@b.com";
const limite = longo.slice(1);

test("emailValido concorda com texto.EmailValido do Go", () => {
  const casos = [
    ["a@b.com", true],
    ["A@B.COM", true],
    ["nome.sobrenome+tag@empresa.com.br", true],
    ["josé@empresa.com.br", true],
    ["a_b@c-d.com", true],
    ["a'b@c.com", true],
    [limite, true], // 254 bytes
    ["", false],
    ["Fulano <a@b.com>", false],
    ["<a@b.com>", false],
    ["a@b", false],
    ["a@.b", false],
    ["a@b.", false],
    ["a b@c.com", false],
    ["a@b.com\n", true], // a web apara as pontas; o Go não apara (quem chama apara antes)
    ["a@b.com\r\nBcc: x@y.com", false],
    ['"a b"@c.com', false],
    ["a@b.com, c@d.com", false],
    ["a@b.com;c@d.com", false],
    ["semarroba.com", false],
    [longo, false], // 255 bytes
  ];
  for (const [entrada, quer] of casos) assert.equal(emailValido(entrada), quer, `emailValido(${JSON.stringify(entrada.slice(0, 40))})`);
  assert.equal(longo.length, 255);
  assert.equal(limite.length, 254);
});

test("emailValido: os casos em que as três telas antigas divergiam", () => {
  assert.equal(emailValido("a,b@c.d"), false); // PrimeiroAcesso aceitava
  assert.equal(emailValido("a;b@c.d"), false);
  assert.equal(emailValido("a@b..c"), false); // PrimeiroAcesso aceitava
  assert.equal(emailValido("a@"), false); // EmailModal habilitava o botão (só pedia «@»)
  assert.equal(emailValido("a@b"), false);
  assert.equal(emailValido("a@@b.com"), false);
  assert.equal(emailValido("@b.com"), false);
  assert.equal(emailValido("a..b@c.com"), false);
  assert.equal(emailValido(".a@b.com"), false);
});

test("emailValido apara as pontas, conta bytes e aceita nulo", () => {
  assert.equal(emailValido("  a@b.com \n"), true);
  assert.equal(emailValido("a@b.com extra"), false);
  assert.equal(emailValido(null), false);
  assert.equal(emailValido(undefined), false);
  assert.equal(emailValido("   "), false);
  // 130 letras «é» = 260 bytes, mesmo com 130 caracteres: passa do limite de 254 bytes (como o `len(s)` do Go).
  assert.equal(emailValido("é".repeat(130) + "@b.com"), false);
});

// UX-39: espelha texto.EnderecoEmail do Go (cadastro antigo guardou «Fulano <a@b.com>»; o envio sempre aceitou).
test("extrairEmail: o endereço de dentro de «Nome <a@b.com>»", () => {
  for (const [entrada, quer] of [
    ["a@b.com", "a@b.com"],
    ["  a@b.com \n", "a@b.com"],
    ["Fulano <a@b.com>", "a@b.com"],
    ["  Fulano de Tal <a@b.com> ", "a@b.com"],
    ["Fulano Jr. <a@b.com>", "a@b.com"],
    ['"Silva, Fulano" <a@b.com>', "a@b.com"],
    ['"Fulano" <a@b.com>', "a@b.com"],
    ["<a@b.com>", "a@b.com"],
    ["josé <jose@empresa.com.br>", "jose@empresa.com.br"],
    ["a@b.com (Fulano)", "a@b.com"], // comentário no fim (RFC 5322)
    ["Fulano <a@b.com> (x)", "a@b.com"],
    ["a@b.com (a) (b)", "a@b.com"], // vários comentários no fim
    ["F\t<a@b.com>", "a@b.com"], // tab entre o nome e o «<» (o Go aceita)
    ["F \t <a@b.com>", "a@b.com"],
    ["a@b.com(x)(y)", "a@b.com"],
    ["a@b.com (a (b))", ""], // aninhado: fora de propósito
    ["Grupo: <a@b.com>;", ""], // fora de propósito: o Go aceita, aqui volta vazio (veja o comentário de extrairEmail)
    ["Fulano <a@[1.2.3.4]>", ""],
    ["(Fulano) a@b.com (x) (y)", ""],
    ["", ""],
    ["   ", ""],
    ["a@", ""],
    ["Fulano <a@>", ""],
    ["Fulano <a@b>", ""],
    ["Fulano <>", ""],
    ["Fulano a@b.com", ""],
    ["Fulano <a@b.com> sobra", ""],
    ["Fulano <a@b.com>, <c@d.com>", ""],
    ["Fulano <a@b.com;c@d.com>", ""],
    ["a@b.com <c@d.com>", ""],
    ["semarroba.com", ""],
  ]) assert.equal(extrairEmail(entrada), quer, `extrairEmail(${JSON.stringify(entrada)})`);
  assert.equal(extrairEmail(null), "");
  assert.equal(extrairEmail(undefined), "");
});

test("dataIsoValida: formato e dia que existe", () => {
  for (const ok of ["2026-12-03", "2026-02-28", "2028-02-29", "2000-02-29", "2026-01-31", "2026-04-30", "0004-02-29"]) assert.equal(dataIsoValida(ok), true, ok);
  for (const ruim of ["2026-02-30", "2026-02-29", "2100-02-29", "2026-13-01", "2026-00-10", "2026-04-31", "2026-12-00", "2026-12-32"]) assert.equal(dataIsoValida(ruim), false, ruim);
  for (const ruim of ["", "2026-1-3", "03/12/2026", "2026-12-03T10:00:00", " 2026-12-03", "2026-12-03 ", "26-12-03", "abcd-ef-gh", "2026-12-03\n"]) assert.equal(dataIsoValida(ruim), false, JSON.stringify(ruim));
  assert.equal(dataIsoValida(null), false);
  assert.equal(dataIsoValida(undefined), false);
});
