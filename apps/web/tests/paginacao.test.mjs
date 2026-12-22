import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import ts from "typescript";
import { faixaDaPagina, totalPaginas } from "../src/lib/paginacao.ts"; // ".ts" explícito: o Node 24 carrega o TypeScript direto.

// DUP-234: as contas do rodapé de paginação e o HTML que cada tela escrevia à mão.

test("faixa «x–y» da página", () => {
  assert.equal(faixaDaPagina(1, 0, 20), "0", "0 itens");
  assert.equal(faixaDaPagina(1, 7, 20), "1–7", "1 página só, parcial");
  assert.equal(faixaDaPagina(1, 20, 20), "1–20", "1 página cheia");
  assert.equal(faixaDaPagina(2, 135, 20), "21–40", "página do meio");
  assert.equal(faixaDaPagina(7, 135, 20), "121–135", "última página parcial");
  assert.equal(faixaDaPagina(1, 1, 20), "1–1");
});

test("total desconhecido conta como zero itens", () => {
  for (const t of [undefined, null, NaN, -3, Infinity]) {
    assert.equal(faixaDaPagina(1, t, 20), "0");
    assert.equal(totalPaginas(t, 20), 1);
  }
});

test("total de páginas: sempre >= 1", () => {
  assert.equal(totalPaginas(0, 20), 1);
  assert.equal(totalPaginas(20, 20), 1);
  assert.equal(totalPaginas(21, 20), 2);
  assert.equal(totalPaginas(135, 20), 7);
  assert.equal(totalPaginas(10, 0), 1, "tamanho inválido não divide por zero");
});

function carregar() {
  const origem = readFileSync(new URL("../src/ui/Paginacao.tsx", import.meta.url), "utf8");
  const js = ts.transpileModule(origem, { compilerOptions: { jsx: ts.JsxEmit.React, module: ts.ModuleKind.CommonJS } }).outputText;
  const modulo = { exports: {} };
  const h = React.createElement;
  const requires = {
    "@phosphor-icons/react": { CaretLeft: ({ className }) => h("svg", { className, "data-i": "l" }), CaretRight: ({ className }) => h("svg", { className, "data-i": "r" }) },
    "./ui": { Button: (p) => h("button", p) },
    "../lib/paginacao": { faixaDaPagina, totalPaginas },
  };
  new Function("module", "exports", "require", "React", js)(modulo, modulo.exports, (id) => requires[id] ?? {}, React);
  return modulo.exports;
}
const { RodapePaginacao: Rodape, BotoesPagina, Paginacao } = carregar();
const html = (props) => renderToStaticMarkup(React.createElement(Rodape, props));
// A11Y-22: a contagem é uma região `status` educada e atômica (a troca de página é lida inteira).
const STATUS = (texto) => `<span role="status" aria-live="polite" aria-atomic="true">${texto}</span>`;

test("PessoasLista/ItensLista: faixa, «Por página», ‹ n/N ›", () => {
  const s = html({ pagina: 2, total: 135, tamanho: 20, paginar() {}, faixa: true, nome: "cliente", plural: "clientes", botoes: "icones", numero: true, porPagina: { valor: 20, mudar() {} } });
  assert.match(s, /^<nav class="pager" aria-label="Paginação de clientes"><span role="status" aria-live="polite" aria-atomic="true">21–40 de 135 clientes<\/span><div class="btns">/);
  assert.match(s, /<span class="muted" style="margin-right:6px">Por página<\/span><select class="mini" aria-label="Itens por página">/);
  assert.match(s, /<button type="button" class="btn" aria-label="Página anterior"><svg class="ic"/);
  assert.match(s, /<span class="num muted">2\/7<\/span>/);
  assert.match(s, /aria-label="Próxima página"><svg class="ic"/);
  assert.equal((s.match(/<option/g) ?? []).length, 9);
});

test("lista vazia e um item só: «0 de 0 clientes», «1–1 de 1 cliente»", () => {
  assert.match(html({ total: 0, tamanho: 20, faixa: true, nome: "cliente", plural: "clientes", botoes: "icones", numero: true }), />0 de 0 clientes<\/span>.*<span class="num muted">1\/1<\/span>/);
  assert.match(html({ total: 1, tamanho: 20, faixa: true, nome: "cliente", plural: "clientes" }), />1–1 de 1 cliente<\/span>/);
});

test("estoque: «N ajustes» à esquerda e Anterior/Próxima; some com uma página só", () => {
  const p = { pagina: 1, total: 45, tamanho: 20, paginar() {}, nome: "ajustes", esconder: "tudo" };
  assert.equal(html(p), `<nav class="pager" aria-label="Paginação de ajustes">${STATUS("45 ajustes")}<div class="btns"><button type="button" class="btn" disabled="">Anterior</button><button type="button" class="btn">Próxima</button></div></nav>`);
  assert.equal(html({ ...p, total: 20 }), "", "20 de 20: sem rodapé");
  assert.match(html({ ...p, pagina: 3 }), /<button type="button" class="btn">Anterior<\/button><button type="button" class="btn" disabled="">Próxima<\/button>/);
});

test("financeiro: soma ao lado, botões ghost com «n de N» só quando há mais de uma página", () => {
  const p = { pagina: 1, total: 3, tamanho: 20, paginar() {}, nome: "boletos", extra: React.createElement("b", { className: "num" }, "R$ 10,00"), botaoClasse: "btn ghost", numero: true, esconder: "botoes" };
  assert.equal(html(p), `<nav class="pager" aria-label="Paginação de boletos">${STATUS('3 boletos · <b class="num">R$ 10,00</b>')}</nav>`);
  assert.match(html({ ...p, total: 41 }), /<div class="btns"><button type="button" class="btn ghost" disabled="">Anterior<\/button><span>1 de 3<\/span><button type="button" class="btn ghost">Próxima<\/button><\/div>/);
});

test("só contagem: sem botões, plural pela quantidade, extra falso não deixa « · »", () => {
  assert.equal(html({ total: 1, nome: "vale", plural: "vales", botoes: false, extra: false }), `<nav class="pager" aria-label="Paginação de vales">${STATUS("1 vale")}</nav>`);
  assert.equal(html({ total: 4, nome: "vale", plural: "vales", botoes: false }), `<nav class="pager" aria-label="Paginação de vales">${STATUS("4 vales")}</nav>`);
  assert.equal(html({ total: 9, nome: "compras", botoes: false }), `<nav class="pager" aria-label="Paginação de compras">${STATUS("9 compras")}</nav>`);
});

test("Configurações: botões ladeiam o texto, sem .btns, com o recuo próprio", () => {
  const s = html({ pagina: 1, total: 30, tamanho: 20, paginar() {}, texto: "Página 1 · 30 conexões", disposicao: "centro", style: { padding: "12px 16px" } });
  assert.equal(s, `<nav class="pager" aria-label="Paginação" style="padding:12px 16px"><button type="button" class="btn" disabled="">Anterior</button>${STATUS("Página 1 · 30 conexões")}<button type="button" class="btn">Próxima</button></nav>`);
});

test("Notificações: data-testid no texto; Movimentações: ícones sem número", () => {
  assert.match(html({ pagina: 1, total: 2, tamanho: 25, texto: "2 avisos", testidTexto: "notif-contagem", numero: true }), /<span role="status" aria-live="polite" aria-atomic="true" data-testid="notif-contagem">2 avisos<\/span>/);
  const m = html({ pagina: 1, total: 5, tamanho: 20, faixa: true, botoes: "icones" });
  assert.match(m, /^<nav class="pager" aria-label="Paginação"><span role="status"[^>]*>1–5 de 5<\/span><div class="btns"><button[^>]*aria-label="Página anterior"[^>]*><svg class="ic" data-i="l"><\/svg><\/button><button[^>]*aria-label="Próxima página"/);
  assert.ok(!m.includes("num muted"));
  const mov = html({ pagina: 1, total: 5, tamanho: 20, faixa: true, botoes: "icones", rotulos: ["Anterior", "Próxima"] });
  assert.match(mov, /aria-label="Anterior"[^>]*><svg[^]*aria-label="Próxima"/);
});

// A11Y-22: o rodapé é um marco de navegação com nome, e a contagem é anunciada.
test("A11Y-22: <nav> com nome «Paginação de {plural ?? nome}»; sem nome, só «Paginação»", () => {
  assert.match(html({ pagina: 1, total: 30, tamanho: 20, paginar() {}, nome: "cliente", plural: "clientes" }), /^<nav class="pager" aria-label="Paginação de clientes">/);
  assert.match(html({ pagina: 1, total: 30, tamanho: 20, paginar() {}, nome: "clientes" }), /^<nav class="pager" aria-label="Paginação de clientes">/);
  assert.match(html({ pagina: 1, total: 30, tamanho: 20, paginar() {}, texto: "Página 1" }), /^<nav class="pager" aria-label="Paginação">/);
  assert.match(html({ total: 1, nome: "cliente", plural: "clientes", botoes: false }), /^<nav class="pager" aria-label="Paginação de clientes">/, "o nome do marco não muda com a contagem (1 ou 2)");
});

test("A11Y-22: a contagem fica num role=status educado e atômico, nos dois leiautes", () => {
  for (const props of [{ nome: "clientes", faixa: true }, { texto: "Página 1", disposicao: "centro" }, { nome: "vales", botoes: false }]) {
    const s = html({ pagina: 2, total: 135, tamanho: 20, paginar() {}, ...props });
    assert.equal((s.match(/role="status"/g) ?? []).length, 1, "uma região só");
    assert.match(s, /<span role="status" aria-live="polite" aria-atomic="true"/);
  }
  assert.match(html({ pagina: 2, total: 135, tamanho: 20, nome: "clientes", plural: "clientes", faixa: true }), /<span role="status"[^>]*>21–40 de 135 clientes<\/span>/);
});

test("A11Y-22: dois rodapés na mesma tela têm nomes diferentes quando recebem nomes diferentes", () => {
  const nome = (props) => html({ total: 30, tamanho: 20, paginar() {}, ...props }).match(/aria-label="(Paginação[^"]*)"/)[1];
  assert.notEqual(nome({ nome: "produtos" }), nome({ nome: "mudanças" }), "CustoLoja");
  assert.notEqual(nome({ texto: "x" }), nome({ nome: "reajustes" }), "ReajustePrecos");
});

test("A11Y-22: o HTML dos botões não mudou", () => {
  const botoes = html({ pagina: 2, total: 50, tamanho: 20, paginar() {}, nome: "ajustes" }).match(/<div class="btns">(.*)<\/div>/)[1];
  assert.equal(botoes, BTN("btn", "", "Anterior") + BTN("btn", "", "Próxima"));
});

// A regra de visibilidade de cada tela (o que o `total > N && (...)` ou o `paginas > 1 && (...)` de antes decidia).
const VISIBILIDADE = [
  // [onde, props, 1 página (total == tamanho): rodapé?, botões?, 2 páginas (total == tamanho + 1): rodapé?, botões?]
  ["Ajustes, Contagens, ListaEspera, Lotes, CustoLoja ×2, Etiquetas, ReajustePrecos ×2, Webhooks", { esconder: "tudo" }, false, false, true, true],
  ["Boletos, Cheques, Lançamentos", { esconder: "botoes" }, true, false, true, true],
  ["PessoasLista, ItensLista, Movimentações, Notificações, Configurações", {}, true, true, true, true],
  ["Compras, Devoluções, Vendas, Vales, Cheques (resumo)", { botoes: false }, true, false, true, false],
];
for (const [onde, props, rodape1, botoes1, rodape2, botoes2] of VISIBILIDADE) {
  test(`visibilidade: ${onde}`, () => {
    const base = { pagina: 1, tamanho: 20, paginar() {}, nome: "itens", ...props };
    const uma = html({ ...base, total: 20 });
    const duas = html({ ...base, total: 21 });
    assert.equal(uma.includes(' class="pager"'), rodape1, "1 página: rodapé");
    assert.equal(uma.includes("<button"), botoes1, "1 página: botões");
    assert.equal(duas.includes(' class="pager"'), rodape2, "2 páginas: rodapé");
    assert.equal(duas.includes("<button"), botoes2, "2 páginas: botões");
  });
}

// DUP-235: o par «Anterior / Próxima» que cada tela escrevia à mão. Cada linha é uma tela: o HTML e a regra de «última página» de antes.
const bp = (props) => renderToStaticMarkup(React.createElement(BotoesPagina, { paginar() {}, ...props }));
const BTN = (cls, rotulo, texto, desabilitado) => `<button type="button" class="${cls}"${rotulo ? ` aria-label="${rotulo}"` : ""}${desabilitado ? ' disabled=""' : ""}>${texto}</button>`;

test("BotoesPagina: primeira, do meio, última e página única", () => {
  assert.equal(bp({ pagina: 1, total: 135, tamanho: 20 }), BTN("btn", "", "Anterior", true) + BTN("btn", "", "Próxima", false));
  assert.equal(bp({ pagina: 3, total: 135, tamanho: 20 }), BTN("btn", "", "Anterior", false) + BTN("btn", "", "Próxima", false));
  assert.equal(bp({ pagina: 7, total: 135, tamanho: 20 }), BTN("btn", "", "Anterior", false) + BTN("btn", "", "Próxima", true), "135/20 = 7 páginas");
  assert.equal(bp({ pagina: 1, total: 20, tamanho: 20 }), BTN("btn", "", "Anterior", true) + BTN("btn", "", "Próxima", true), "20 de 20: página única");
  assert.equal(bp({ pagina: 1, total: 0, tamanho: 20 }), BTN("btn", "", "Anterior", true) + BTN("btn", "", "Próxima", true), "vazia");
  assert.equal(bp({ pagina: 1, total: undefined, tamanho: 20 }), BTN("btn", "", "Anterior", true) + BTN("btn", "", "Próxima", true), "total desconhecido");
});

test("BotoesPagina: a regra nova bate com `pagina * N >= total` de antes, em todo total e página", () => {
  for (const N of [10, 15, 20, 25, 50, 100]) {
    for (let total = 0; total <= 3 * N + 1; total++) {
      for (let pagina = 1; pagina <= 5; pagina++) {
        const antes = pagina * N >= total;
        const s = bp({ pagina, total, tamanho: N });
        assert.equal(s.endsWith('disabled="">Próxima</button>'), antes, `N=${N} total=${total} pagina=${pagina}`);
        assert.equal(s.startsWith('<button type="button" class="btn" disabled="">'), pagina <= 1);
      }
    }
  }
});

// [tela, props, HTML que a tela devolvia à mão, na página 2 de 3]
const TELAS = [
  ["canais (Paginas): btn sm", { botaoClasse: "btn sm" }, BTN("btn sm", "", "Anterior") + BTN("btn sm", "", "Próxima")],
  ["Segurança: «Página 2 de 3» muted no meio", { meio: React.createElement("span", { className: "muted" }, "Página ", 2, " de ", 3) }, BTN("btn", "", "Anterior") + '<span class="muted">Página 2 de 3</span>' + BTN("btn", "", "Próxima")],
  ["Bloqueios, Conciliação: «Página 2» no meio", { meio: React.createElement("span", null, "Página ", 2) }, BTN("btn", "", "Anterior") + "<span>Página 2</span>" + BTN("btn", "", "Próxima")],
  ["MigrarPelaAPI: btn ghost e small muted", { botaoClasse: "btn ghost", meio: React.createElement("small", { className: "muted" }, "Página 2 de 3") }, BTN("btn ghost", "", "Anterior") + '<small class="muted">Página 2 de 3</small>' + BTN("btn ghost", "", "Próxima")],
  ["Relatorio: aria-label nos dois", { rotulos: ["Página anterior", "Próxima página"] }, BTN("btn", "Página anterior", "Anterior") + BTN("btn", "Próxima página", "Próxima")],
  ["Campanhas, Promoções: só o par", {}, BTN("btn", "", "Anterior") + BTN("btn", "", "Próxima")],
];
for (const [tela, props, esperado] of TELAS) {
  test(`BotoesPagina, HTML de ${tela}`, () => {
    assert.equal(bp({ pagina: 2, total: 50, tamanho: 20, ...props }), esperado);
  });
}

test("BotoesPagina: o clique pede a página vizinha", () => {
  const pedidos = [];
  const el = BotoesPagina({ pagina: 4, total: 200, tamanho: 20, paginar: (p) => pedidos.push(p) });
  const [anterior, proxima] = [el.props.children[0], el.props.children[2]];
  anterior.props.onClick();
  proxima.props.onClick();
  assert.deepEqual(pedidos, [3, 5]);
});

test("BotoesPagina: com ícones o rótulo vai no aria-label e o botão traz o ícone", () => {
  const s = bp({ pagina: 2, total: 50, tamanho: 20, icones: true, rotulos: ["Anterior", "Próxima"] });
  assert.equal(s, '<button type="button" class="btn" aria-label="Anterior"><svg class="ic" data-i="l"></svg></button><button type="button" class="btn" aria-label="Próxima"><svg class="ic" data-i="r"></svg></button>');
});

// DUP-238: o `Paginacao` (ROI, promoções, contagem cíclica) usa o mesmo par do `BotoesPagina`.
const pg = (props) => renderToStaticMarkup(React.createElement(Paginacao, { paginar() {}, tamanho: 10, ...props }));

test("Paginacao: nav, classe, «Página 2 de 5» entre os botões", () => {
  assert.equal(pg({ pagina: 2, total: 45 }), `<nav aria-label="Paginação" class="roi-paginacao"><button type="button" class="btn">Anterior</button><span>Página 2 de 5</span><button type="button" class="btn">Próxima</button></nav>`);
});

test("Paginacao: «Anterior» desabilitado na primeira página e «Próxima» na última", () => {
  const primeira = pg({ pagina: 1, total: 45 });
  assert.match(primeira, /<button type="button" class="btn" disabled="">Anterior<\/button><span>Página 1 de 5<\/span><button type="button" class="btn">Próxima<\/button>/);
  const ultima = pg({ pagina: 5, total: 45 });
  assert.match(ultima, /<button type="button" class="btn">Anterior<\/button><span>Página 5 de 5<\/span><button type="button" class="btn" disabled="">Próxima<\/button>/);
});

test("Paginacao: com uma página só não mostra nada; fora do intervalo ainda mostra", () => {
  assert.equal(pg({ pagina: 1, total: 10 }), "");
  assert.equal(pg({ pagina: 1, total: 0 }), "");
  assert.match(pg({ pagina: 2, total: 0 }), /Página 2 de 1/, "página além do fim (lista esvaziou): continua dando a volta");
});

test("Paginacao: o clique pede a página vizinha", () => {
  const pedidos = [];
  const nav = Paginacao({ pagina: 3, total: 45, tamanho: 10, paginar: (p) => pedidos.push(p) });
  const [par] = React.Children.toArray(nav.props.children);
  const botoes = BotoesPagina(par.props);
  const [ant, , prox] = botoes.props.children;
  ant.props.onClick();
  prox.props.onClick();
  assert.deepEqual(pedidos, [2, 4]);
});
