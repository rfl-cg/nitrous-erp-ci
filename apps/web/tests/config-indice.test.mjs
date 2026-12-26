import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// TEST-98: o índice da central de configurações (`pages/configIndice.ts`): a busca sem acento nem maiúscula e o contrato dos destinos.
// A central só mostra uma opção cuja rota está registrada (`ConfigCentral.tsx`), então um `to` com erro de digitação some da tela calado.
// Aqui ele reprova: o `router.tsx` é lido como texto (importá-lo puxaria a aplicação inteira) e cada `to` tem de bater com um `path` dele.

const { configIndice, normalizarConfig } = await carregar("pages/configIndice.ts");
const roteador = readFileSync(new URL("../src/router.tsx", import.meta.url), "utf8");

/** Os `path` do roteador: os literais (`path: "/x"`) e os de modelo (`path: \`/x/${rota}\``, com cada `${…}` valendo um trecho). */
const literais = new Set([...roteador.matchAll(/path:\s*"([^"]+)"/g)].map((m) => m[1]));
const modelos = [...roteador.matchAll(/path:\s*`([^`]+)`/g)]
  .map((m) => m[1])
  .filter((p) => p.startsWith("/")) // `${base}/novo` não diz a rota inteira
  .map((p) => new RegExp(`^${p.replace(/[.*+?^()|[\]\\]/g, "\\$&").replace(/\$\{[^}]+\}/g, "[^/]+")}$`));
const rotaExiste = (caminho) => literais.has(caminho) || modelos.some((re) => re.test(caminho));

test("normalizarConfig: minúsculas e sem acento", () => {
  assert.equal(normalizarConfig("Certificado Digital"), "certificado digital");
  assert.equal(normalizarConfig("Configurações de Inscrição Estadual"), "configuracoes de inscricao estadual");
  assert.equal(normalizarConfig("AÇÃO ÀÉÎÕÜ"), "acao aeiou");
  assert.equal(normalizarConfig("e-mail 30/60/90"), "e-mail 30/60/90"); // o resto fica
  assert.equal(normalizarConfig(""), "");
  // composta (a + acento solto) e pré-composta dão o mesmo
  assert.equal(normalizarConfig("á"), normalizarConfig("á"));
});

test("a busca da central acha pela palavra sem acento, e o texto de busca de cada opção já está normalizável", () => {
  const acha = (busca) => {
    const termos = normalizarConfig(busca).split(/\s+/).filter(Boolean);
    return configIndice.filter((o) => termos.every((t) => normalizarConfig(`${o.titulo} ${o.descricao} ${o.palavras}`).includes(t))).map((o) => o.titulo);
  };
  assert.ok(acha("usuarios").includes("Usuários"));
  assert.ok(acha("USUÁRIOS").includes("Usuários"));
  assert.ok(acha("gestao").includes("Migrar do GestãoClick"));
  assert.ok(acha("gestaoclick").includes("Migrar do GestãoClick"));
  assert.ok(acha("certificado a1").includes("Certificado digital"));
  assert.deepEqual(acha("zzzz-nada"), []);
});

test("contrato: cada opção tem título, descrição, seção e palavras, e o título não se repete", () => {
  assert.ok(configIndice.length >= 30);
  const titulos = configIndice.map((o) => o.titulo);
  assert.equal(new Set(titulos).size, titulos.length, `título repetido: ${titulos.filter((t, i) => titulos.indexOf(t) !== i).join(", ")}`);
  for (const o of configIndice) {
    for (const campo of ["titulo", "descricao", "secao", "palavras"]) assert.ok(typeof o[campo] === "string" && o[campo].trim(), `«${o.titulo}»: ${campo} vazio`);
    assert.ok(o.perm === undefined || /^[a-z_.]+(\|[a-z_.]+)*$/.test(o.perm), `«${o.titulo}»: permissão «${o.perm}» fora do formato (a|b)`);
  }
  assert.equal(new Set(configIndice.map((o) => o.to)).size, configIndice.length, "dois cartões apontam para o mesmo destino");
});

test("contrato: todo destino (`to`) é uma rota que existe no router.tsx", () => {
  assert.ok(literais.size > 100, "o leitor do roteador deve achar as rotas");
  const faltam = [];
  for (const o of configIndice) {
    assert.ok(o.to.startsWith("/"), `«${o.titulo}»: o destino «${o.to}» deve começar com «/»`);
    const caminho = o.to.split("?")[0];
    if (!rotaExiste(caminho)) faltam.push(`${o.titulo} → ${o.to}`);
  }
  assert.deepEqual(faltam, [], "destinos sem rota registrada (a central os esconde calada)");
});
