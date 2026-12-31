// EMAIL-63: regras de domínio do campo de e-mail (o que sugerir depois do `@` e que erro de digitação apontar).
import assert from "node:assert/strict";
import { test } from "node:test";
import { completarDominio, correcaoDeEmail, corrigirDominio, DOMINIOS, dominioProprio, sugestoesDeDominio, ultimoEndereco } from "../src/lib/email-dominios.ts";

test("sem `@`, ou sem nada antes dele, não há sugestão", () => {
  for (const v of ["", "maria", "@", "@g", "  @g", "maria@@g", "Maria Souza <maria@g"]) assert.deepEqual(sugestoesDeDominio(v), [], v);
});

test("depois do `@` aparecem os domínios, filtrados pelo que já foi digitado", () => {
  assert.deepEqual(sugestoesDeDominio("maria@"), DOMINIOS);
  assert.deepEqual(sugestoesDeDominio("maria@h"), ["hotmail.com"]);
  assert.deepEqual(sugestoesDeDominio("maria@Y"), ["yahoo.com.br"]);
  assert.deepEqual(sugestoesDeDominio("maria@xyz"), []);
});

test("domínio inteiro e conhecido não abre a lista", () => {
  for (const d of ["gmail.com", "yahoo.com", "hotmail.com.br", "email.com"]) assert.deepEqual(sugestoesDeDominio(`maria@${d}`), [], d);
});

test("o domínio da empresa entra primeiro, e só quando não é de provedor comum", () => {
  assert.equal(dominioProprio("ana@loja.nitrous.test"), "loja.nitrous.test");
  for (const e of ["ana@gmail.com", "ana@yahoo.com", "ana", undefined]) assert.equal(dominioProprio(e), undefined);
  assert.equal(sugestoesDeDominio("maria@", "loja.nitrous.test")[0], "loja.nitrous.test");
  assert.deepEqual(sugestoesDeDominio("maria@lo", "loja.nitrous.test"), ["loja.nitrous.test"]);
  assert.equal(corrigirDominio("hotmai.com", "hotmai.com"), null);
});

test("vários endereços no mesmo campo: completa o último", () => {
  const v = "ana@nitrous.test; bia@gm";
  assert.deepEqual(sugestoesDeDominio(v), ["gmail.com"]);
  assert.equal(completarDominio(v, "gmail.com"), "ana@nitrous.test; bia@gmail.com");
  assert.equal(completarDominio("ana@nitrous.test,bia@", "uol.com.br"), "ana@nitrous.test,bia@uol.com.br");
  assert.equal(ultimoEndereco("ana@nitrous.test, ").dominio, null);
});

test("não oferece o que passaria do `maxLength` do campo", () => {
  assert.deepEqual(sugestoesDeDominio("maria@", undefined, 15), ["gmail.com", "live.com"]);
  assert.deepEqual(sugestoesDeDominio("maria@h", undefined, 16), []);
  assert.deepEqual(sugestoesDeDominio("maria@h", undefined, 17), ["hotmail.com"]);
  // vários endereços: conta o campo inteiro
  assert.deepEqual(sugestoesDeDominio("ana@nitrous.test; bia@gm", undefined, 30), []);
  assert.equal(sugestoesDeDominio("maria@", undefined, -1).length, DOMINIOS.length);
  assert.equal(correcaoDeEmail("ana@gmai.com", undefined, 12), null);
  assert.equal(correcaoDeEmail("ana@gmai.com", undefined, 13).valor, "ana@gmail.com");
});

test("erros comuns de domínio", () => {
  const casos = {
    "gmial.com": "gmail.com",
    "gmai.com": "gmail.com",
    "gmail.co": "gmail.com",
    "gmail.con": "gmail.com",
    "gmail.com.br": "gmail.com",
    gmail: "gmail.com",
    "hotmail.con": "hotmail.com",
    "hotmial.com": "hotmail.com",
    "outlok.com": "outlook.com",
    "yaho.com.br": "yahoo.com.br",
    "uol.com.b": "uol.com.br",
    "empresa.con.br": "empresa.com.br",
    "empresa.combr": "empresa.com.br",
    "empresa.cmo": "empresa.com",
  };
  for (const [errado, certo] of Object.entries(casos)) assert.equal(corrigirDominio(errado), certo, errado);
});

test("domínio que existe não é corrigido", () => {
  for (const d of [...DOMINIOS, "mail.com", "email.com", "yahoo.com", "ymail.com", "outlook.pt", "empresa.com.br", "terra.com", "nitrous.test", "", "g"]) assert.equal(corrigirDominio(d), null, d);
});

test("o aviso troca só o domínio errado e nunca mexe no resto", () => {
  assert.deepEqual(correcaoDeEmail("ana@gmial.com"), { dominio: "gmail.com", valor: "ana@gmail.com", escrevendo: false });
  assert.equal(correcaoDeEmail("ana@gmial.com; bia@nitrous.test").valor, "ana@gmail.com; bia@nitrous.test");
  // ainda a caminho de um domínio conhecido: quem chama espera a pausa da digitação
  assert.equal(correcaoDeEmail("ana@gmail.co").escrevendo, true);
  assert.equal(correcaoDeEmail("ana@gmail.co; bia@").escrevendo, false);
  assert.equal(correcaoDeEmail("ana@gmail.com"), null);
});
