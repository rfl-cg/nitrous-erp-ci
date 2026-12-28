import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { runInNewContext } from "node:vm";
import { automaticoDoAparelho, automaticoNaJanela, AUTOMATICO, cabe, ehModoVendedor, ehTamanho, rotuloDoTamanho, tamanhoEfetivo, tamanhoNaJanela, vizinho } from "../src/lib/tamanho-tela.ts";

// A-01: o limite por aparelho do Tamanho da tela (a largura efetiva, janela ÷ zoom, nunca abaixo de 320 px).
test("computador e tablet aceitam os seis tamanhos", () => {
  for (const largura of [1920, 1366, 1180, 1024, 820]) for (const t of [90, 100, 110, 125, 150, 175]) assert.equal(tamanhoEfetivo(t, largura), t, `${t}% em ${largura}`);
});

test("celular limita ao que cabe e não muda o valor pedido", () => {
  assert.equal(tamanhoEfetivo(175, 390), 110);
  assert.equal(tamanhoEfetivo(150, 360), 110);
  assert.equal(tamanhoEfetivo(125, 390), 110);
  assert.equal(tamanhoEfetivo(110, 360), 110);
  assert.equal(tamanhoEfetivo(100, 360), 100);
  assert.equal(tamanhoEfetivo(90, 360), 90);
  assert.equal(tamanhoEfetivo(175, 600), 175); // 600 / 1,75 = 342 px
  assert.equal(tamanhoEfetivo(175, 500), 150); // 500 / 1,75 = 285 < 320; 500 / 1,5 = 333
});

test("valor fora da lista vale 100%", () => {
  assert.equal(tamanhoEfetivo(130, 1366), 100);
  assert.equal(tamanhoEfetivo(NaN, 1366), 100);
  assert.equal(ehTamanho(125), true);
  assert.equal(ehTamanho(200), false);
});

test("menores que 100% sempre cabem; os atalhos pulam o que não cabe e param nas pontas", () => {
  assert.equal(cabe(90, 200), true);
  assert.equal(cabe(125, 390), false);
  assert.equal(vizinho(100, 1, 390), 110);
  assert.equal(vizinho(110, 1, 390), 110); // 125% não cabe em 390
  assert.equal(vizinho(100, -1, 390), 90);
  assert.equal(vizinho(90, -1, 390), 90);
  assert.equal(vizinho(175, 1, 1366), 175);
  assert.equal(vizinho(150, 1, 1366), 175);
});

// TAMANHO-62: quem nunca escolheu fica no automático do aparelho.
const pc = (tela, janelaFora = tela, janelaDentro = janelaFora) => ({ mouse: true, tela, janelaFora, janelaDentro });

test("automático: 125% em computador com tela de 1600 px ou mais; 100% no resto", () => {
  assert.equal(automaticoDoAparelho(pc(1920)), 125);
  assert.equal(automaticoDoAparelho(pc(2560)), 125);
  assert.equal(automaticoDoAparelho(pc(1600)), 125);
  assert.equal(automaticoDoAparelho(pc(1599)), 100);
  assert.equal(automaticoDoAparelho(pc(1536)), 100); // Full HD com a escala do Windows em 125%
  assert.equal(automaticoDoAparelho(pc(1366)), 100);
  assert.equal(automaticoDoAparelho({ ...pc(1920), mouse: false }), 100); // toque
});

test("automático: o navegador já ampliado não amplia de novo, e o tamanho da janela não conta", () => {
  assert.equal(automaticoDoAparelho(pc(1920, 1920, 1536)), 100); // zoom do navegador em 125%
  assert.equal(automaticoDoAparelho(pc(1920, 1920, 1745)), 125); // 110%: ainda sobram 1745 px
  assert.equal(automaticoDoAparelho(pc(2560, 2560, 2048)), 125); // monitor grande a 125%
  assert.equal(automaticoDoAparelho(pc(1366, 1366, 1708)), 100); // notebook com o navegador a 80% não vira tela grande
  assert.equal(automaticoDoAparelho(pc(1920, 960)), 125); // janela em meia tela
  assert.equal(automaticoDoAparelho(pc(1920, 976, 960)), 125); // bordas da janela não maximizada
});

test("automático: o Modo vendedor fica de fora, e o rótulo diz o que vale na tela", () => {
  for (const c of ["/campo", "/campo/", "/campo/pedido"]) assert.equal(ehModoVendedor(c), true, c);
  for (const c of ["/", "/campos", "/vendas/crm-campo", "/configuracoes/vendas-campo"]) assert.equal(ehModoVendedor(c), false, c);
  assert.equal(rotuloDoTamanho(AUTOMATICO, 125), "Automático (125% nesta tela)");
  assert.equal(rotuloDoTamanho(100, 125), "100%");
});

test("automático: só amplia se a janela continuar de computador (768 px efetivos)", () => {
  assert.equal(automaticoNaJanela(125, 950), 100); // meia tela num monitor de 1920: a 125% viraria celular
  assert.equal(automaticoNaJanela(125, 959), 100);
  assert.equal(automaticoNaJanela(125, 960), 125);
  assert.equal(automaticoNaJanela(125, 1920), 125);
  assert.equal(automaticoNaJanela(100, 500), 100);
});

test("celular em pé e janela estreita não têm zoom, mesmo com uma escolha antiga guardada", () => {
  for (const t of [90, 125, 175]) assert.equal(tamanhoNaJanela(t, 390), 100);
  assert.equal(tamanhoNaJanela(150, 767), 100);
  assert.equal(tamanhoNaJanela(150, 768), 150);
  assert.equal(tamanhoNaJanela(175, 1180), 175);
});

// A primeira pintura é o script do index.html, que não importa módulos: ele tem de dar o mesmo resultado que este módulo.
test("o script da primeira pintura faz a mesma conta", () => {
  const html = readFileSync(new URL("../index.html", import.meta.url), "utf8");
  const script = html.slice(html.indexOf("<script>") + "<script>".length, html.indexOf("// A-01: o zoom não muda as media queries."));
  const pintar = ({ mouse, tela, janelaFora, janelaDentro, caminho = "/", dica = null }) => {
    const raiz = { dataset: {}, style: { setProperty() {} } };
    runInNewContext(script, {
      document: { documentElement: raiz },
      location: { pathname: caminho },
      localStorage: { getItem: (k) => (k === "nitrous:tamanho-tela" ? dica : null) },
      screen: { width: tela },
      outerWidth: janelaFora,
      innerWidth: janelaDentro,
      matchMedia: (q) => ({ matches: q.includes("pointer: fine") ? mouse : false }),
    });
    return Number(raiz.dataset.zoom || 100);
  };
  for (const mouse of [true, false]) {
    for (const [tela, fora, dentro] of [[1920, 1920, 1920], [2560, 2560, 2560], [1600, 1600, 1600], [1599, 1599, 1599], [1536, 1536, 1536], [1920, 1920, 1536], [1920, 1920, 1745], [1920, 976, 960], [1366, 1366, 1708], [390, 390, 390], [1920, 966, 950], [1920, 975, 959], [1920, 976, 960], [1920, 784, 768]]) {
      const a = { mouse, tela, janelaFora: fora, janelaDentro: dentro };
      const automatico = automaticoNaJanela(automaticoDoAparelho(a), dentro);
      assert.equal(pintar(a), tamanhoNaJanela(automatico, dentro), JSON.stringify(a));
      assert.equal(pintar({ ...a, caminho: "/campo" }), 100, "Modo vendedor sem escolha");
      // escolha guardada vale em qualquer aparelho, inclusive 100% numa tela grande; abaixo de 768 px não vale (CEL-01)
      for (const dica of [90, 100, 150]) assert.equal(pintar({ ...a, dica: String(dica) }), tamanhoNaJanela(dica, dentro), `${JSON.stringify(a)} dica ${dica}`);
      assert.equal(pintar({ ...a, dica: "200" }), tamanhoNaJanela(automatico, dentro), "dica inválida é ignorada");
    }
  }
});
