// Testa o scripts/check-links.mjs com código sintético bom e ruim. Rode: node --test scripts/check-links.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { analisar } from "./check-links.mjs";

test("código bom passa: linkWeb, href fixo, comentário", () => {
  assert.deepEqual(analisar(`<a href={linkWeb(a.permalink)} target="_blank">x</a>`), []);
  assert.deepEqual(analisar(`<a href="https://a.com" target="_blank">x</a>`), []);
  assert.deepEqual(analisar(`<a href={`+"`/x/${id}`"+`}>x</a>`), []);
  assert.deepEqual(analisar(`<a href={linkWhatsApp(p.celular)}>x</a>`), []);
  assert.deepEqual(analisar(`// <a href={a.permalink}>\nconst a = 1;`), []);
});

test("href direto de campo de endereço reprova, com a linha certa", () => {
  const a = analisar(`const a = 1;\n<a href={a.permalink} target="_blank">x</a>`);
  assert.equal(a.length, 1);
  assert.equal(a[0].linha, 2);
  assert.equal(analisar(`<a href={p.anuncio_link}>x</a>`).length, 1);
  assert.equal(analisar(`<a href={d.url}>x</a>`).length, 1);
  assert.equal(analisar(`<a href={p.navegar_url}>x</a>`).length, 1);
});

test("«// link-web:ok motivo» libera o ponto; sem motivo não", () => {
  assert.equal(analisar(`<a href={p.navegar_url}>x</a> // link-web:ok montado por nós`).length, 0);
  assert.equal(analisar(`<a href={p.navegar_url}>x</a> // link-web:ok`).length, 1);
});
