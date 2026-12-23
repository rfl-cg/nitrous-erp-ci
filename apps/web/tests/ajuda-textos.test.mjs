import assert from "node:assert/strict";
import test from "node:test";
import { carregar } from "./offline-ambiente.mjs";

// TEST-98: a ajuda por tela (`ajuda/textos.ts`, YT-08): qual texto abre em cada caminho (o padrão mais específico que casa) e o contrato do mapa.
// O código é o de produção; o mapa `AJUDAS` é o de verdade, e o `$x` (que nenhum padrão de hoje usa) é testado com um padrão provisório que sai no fim.

const { AJUDAS, acharAjuda } = await carregar("ajuda/textos.ts");

/** Põe padrões provisórios no mapa só durante o teste. */
function comPadroes(extras, fn) {
  const antes = AJUDAS.length;
  AJUDAS.push(...extras.map((padrao) => ({ padrao, tela: `provisório ${padrao}`, texto: "t", como: [] })));
  try { return fn(); } finally { AJUDAS.length = antes; }
}
const tela = (caminho) => acharAjuda(caminho)?.tela;

test("o padrão mais específico que casa ganha; sub-tela sem texto herda a da tela-mãe", () => {
  assert.equal(tela("/vendas"), "Vendas");
  assert.equal(tela("/vendas/devolucoes"), "Trocas e devoluções"); // mais específico que /vendas
  assert.equal(tela("/vendas/devolucoes/abc"), "Trocas e devoluções"); // sub-tela da mãe
  assert.equal(tela("/vendas/nova"), "Vendas"); // sem texto próprio: herda
  assert.equal(tela("/vendas/123/editar"), "Vendas");
  assert.equal(tela("/configuracoes/empresa"), "Dados da empresa");
  assert.equal(tela("/configuracoes/outra-coisa"), "Configurações");
  assert.equal(tela("/estoque/compras-produtos/nova"), "Compras de produtos");
});

test("a raiz só casa a raiz; caminho sem ajuda devolve undefined", () => {
  assert.equal(tela("/"), "Painel");
  assert.equal(tela(""), "Painel");
  assert.equal(tela("/qualquer-coisa"), undefined); // a raiz não vira ajuda de todas as telas
  assert.equal(tela("/inexistente/outra"), undefined);
  assert.equal(acharAjuda("/vendasx"), undefined); // o trecho tem de ser igual, não um começo de palavra
  assert.equal(tela("/estoque"), undefined); // a mãe «/estoque» não tem texto, e as filhas não valem para ela
  assert.equal(tela("/vendas/"), "Vendas"); // barra no fim não muda
});

test("o «?» do endereço é ignorado", () => {
  assert.equal(tela("/vendas?x=1"), "Vendas");
  assert.equal(tela("/vendas/devolucoes?aba=a&x=1"), "Trocas e devoluções");
  assert.equal(tela("/?x=1"), "Painel");
  assert.equal(tela("/inexistente?x=1"), undefined);
  assert.equal(tela("/configuracoes?q=empresa/lojas"), "Configurações"); // o que vem depois do «?» não conta como trecho
});

test("«$x» casa qualquer trecho; com o mesmo número de trechos, vale o primeiro do mapa", () => {
  comPadroes(["/zz/$x/detalhe"], () => {
    assert.equal(tela("/zz/abc/detalhe"), "provisório /zz/$x/detalhe");
    assert.equal(tela("/zz/999/detalhe/mais"), "provisório /zz/$x/detalhe");
    assert.equal(tela("/zz/abc"), undefined); // curto demais
    assert.equal(tela("/zz/abc/outro"), undefined); // o trecho literal tem de bater
  });
  comPadroes(["/zz/$x", "/zz/fixo"], () => {
    assert.equal(tela("/zz/fixo"), "provisório /zz/$x"); // mesmo tamanho: vale o primeiro do mapa, o curinga não perde por ser curinga
    assert.equal(tela("/zz/qualquer"), "provisório /zz/$x");
  });
  comPadroes(["/zz/fixo", "/zz/$x"], () => assert.equal(tela("/zz/fixo"), "provisório /zz/fixo")); // …e a ordem do mapa decide o empate
  assert.equal(tela("/zz/abc/detalhe"), undefined); // saiu do mapa
});

test("contrato do mapa: todo padrão é único, começa com «/» e não tem «?» nem barra no fim", () => {
  const padroes = AJUDAS.map((h) => h.padrao);
  assert.ok(padroes.length > 40);
  assert.equal(new Set(padroes).size, padroes.length, `padrão repetido: ${padroes.filter((p, i) => padroes.indexOf(p) !== i).join(", ")}`);
  for (const p of padroes) {
    assert.ok(p.startsWith("/"), `o padrão «${p}» deve começar com «/»`);
    assert.ok(!p.includes("?"), `o padrão «${p}» não pode ter «?»`);
    assert.ok(p === "/" || !p.endsWith("/"), `o padrão «${p}» não pode terminar com «/»`);
  }
  for (const h of AJUDAS) {
    assert.ok(h.tela && h.texto, `«${h.padrao}» precisa de tela e texto`);
    assert.equal(acharAjuda(h.padrao)?.padrao, h.padrao, `«${h.padrao}» deve achar a si mesmo`); // nenhum padrão fica escondido por outro
  }
});
