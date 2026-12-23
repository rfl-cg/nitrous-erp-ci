import assert from "node:assert/strict";
import test from "node:test";
import { fonte, linhaCom } from "./fonte-pagina.mjs";

// A11Y-26 (WCAG 4.1.3): o quadro de entregas anuncia o carregamento uma vez, num aviso só no alto;
// o «Carregando…» das colunas fica à vista, mas escondido do leitor de tela.

const quadro = fonte("vendas/EntregasQuadro.tsx");

test("o aviso do alto é um status só para o leitor de tela", () => {
  const [l] = linhaCom(quadro, "const avisoCarregando");
  assert.match(l, /<span className="sr-only" role="status">/);
  assert.match(l, /\{anuncio\}/);
});

test("o aviso nasce vazio e ganha o texto depois de montado (leitores de tela não anunciam texto da montagem)", () => {
  assert.match(quadro, /useState\(""\)/);
  const [e] = linhaCom(quadro, "setAnuncio(carregando");
  assert.match(e, /useEffect\(/);
  assert.match(e, /Carregando as entregas…/);
});

test("o aviso entra no celular e no computador, uma vez em cada", () => {
  assert.equal(linhaCom(quadro, "{avisoCarregando}").length, 2);
});

test("o kc-vazio das colunas não anuncia: o texto «Carregando…» fica aria-hidden", () => {
  for (const l of linhaCom(quadro, 'className="kc-vazio"')) {
    assert.doesNotMatch(l, /"Carregando…"/);
    assert.match(l, /<TextoCarregando \/>/);
  }
  const [t] = linhaCom(quadro, "Carregando…</span>");
  assert.match(t, /<span aria-hidden="true">Carregando…<\/span>/);
});
