import assert from "node:assert/strict";
import test from "node:test";
import { fonte, linhaCom } from "./fonte-pagina.mjs";

// A11Y-25 (WCAG 4.1.3): o «Carregando…» solto na tela é anunciado (`role="status"`), como o `<Spinner>`.

test("os textos «Carregando…» soltos têm role=status no mesmo elemento", () => {
  for (const [arq, trecho] of [
    ["vendas/LoteNotas.tsx", "Carregando…</p>"],
    ["estoque/RecebimentoCompra.tsx", "Carregando…</p>"],
    ["estoque/DevolucaoCompra.tsx", "Carregando…</p>"],
    ["estoque/SugestaoCompra.tsx", "Carregando…</p>"],
    ["relatorios/AgendarEnvio.tsx", "Carregando pessoas…"],
    ["marketing/Publico.tsx", "Carregando preferências…"],
    ["itens/TagsLote.tsx", "Carregando tags…"],
  ]) {
    for (const l of linhaCom(fonte(arq), trecho)) assert.match(l, /role="status"/, `${arq}: ${trecho}`);
  }
});

test("na contagem do campo, «Carregando…» e «Nenhum produto contado» são o mesmo status", () => {
  const [l] = linhaCom(fonte("campo/Contagem.tsx"), "Nenhum produto contado");
  assert.match(l, /<p className="cp-nota" role="status">\{minhas\.isLoading \? "Carregando…"/);
});
