import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import test from "node:test";
import { rotasDoRouter } from "../../../scripts/cobertura-rotas.mjs";
import { buscarNoMenu, colunasDoMenu, itemAtivo } from "../src/shell/menu-regras.ts";
import { gruposVisiveis, itensDe, modulos, moduloVisivel, nomeCompleto } from "../src/shell/modules.ts";

// MENU-62: a guarda do menu. Todo destino existe no roteador, aparece num lugar só, pede a permissão da tela e acende
// exatamente um módulo; o Ctrl K acha os nomes antigos.

const rotas = rotasDoRouter(readFileSync(new URL("../src/router.tsx", import.meta.url), "utf8"));
const caminhos = new Set(rotas.map((r) => r.caminho));
// /relatorios/$grupo e /relatorios/$grupo/$id valem para qualquer texto; quem diz o que existe é o catálogo de relatórios.
const pasta = new URL("../../../api/internal/relatorios/", import.meta.url);
const catalogo = readdirSync(pasta).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go")).map((f) => readFileSync(new URL(f, pasta), "utf8")).join("\n");
const relatorio = (to) => {
  const m = /^\/relatorios\/([a-z]+)(?:\/([a-z0-9-]+))?$/.exec(to);
  return !!m && new RegExp(`Grupo\\w+\\s*=\\s*"${m[1]}"`).test(catalogo) && (!m[2] || catalogo.includes(`ID: "${m[2]}"`));
};
const existe = (to) => caminhos.has(to) || relatorio(to);
const entradas = modulos.flatMap((m) => itensDe(m).map((item) => ({ modulo: m.id, item })));
const destino = (s) => s.to + (s.search ? `?${new URLSearchParams(s.search)}` : "");
const chave = (to, search) => {
  const a = itemAtivo(modulos, to, search);
  return a && `${a.modulo}${a.item ? `:${nomeCompleto(a.item)}` : ""}`;
};

test("todo destino do menu existe no roteador", () => {
  const faltam = [...entradas.map((e) => e.item.to), ...modulos.flatMap((m) => (m.to ? [m.to] : []))].filter((to) => !existe(to));
  assert.deepEqual(faltam, []);
  assert.equal(existe("/relatorios/nao-existe"), false);
});

test("nenhuma tela aparece em dois lugares, e os nomes completos não se repetem", () => {
  const repetidos = (lista) => lista.filter((v, i) => lista.indexOf(v) !== i);
  assert.deepEqual(repetidos(entradas.map((e) => destino(e.item))), []);
  assert.deepEqual(repetidos(entradas.map((e) => nomeCompleto(e.item))), []);
  for (const m of modulos) for (const g of m.grupos ?? []) assert.deepEqual(repetidos(g.itens.map((s) => s.label)), [], `${m.label} › ${g.titulo}`);
});

test("o nome completo contém o rótulo que está à vista (WCAG 2.5.3)", () => {
  const fora = entradas.filter(({ item }) => !nomeCompleto(item).toLowerCase().includes(item.label.toLowerCase()));
  assert.deepEqual(fora.map((e) => e.item.label), []);
});

test("só as telas abertas a qualquer pessoa da empresa ficam sem permissão no menu", () => {
  const sem = entradas.filter((e) => !e.item.perm).map((e) => e.item.to).sort();
  assert.deepEqual(sem, ["/configuracoes", "/configuracoes/aplicativos", "/configuracoes/delegacoes", "/configuracoes/numeracoes", "/plano"]);
});

test("toda tela da casca acende um módulo; ficam de fora só as públicas, o Modo vendedor e os redirecionamentos", () => {
  const fora = /^\/(login|cadastro$|cancelar-troca-email|confirmar-email|a$|esqueci-senha|redefinir-senha|pedido\/|cotacao\/|status$|lead\/|pesquisa\/|p\/|catalogo\/|nfe\/danfe\/|portal\/|consentimento\/|d\/|imprimir\/|configurar$|contador|oauth\/|campo|suporte-entrar|\$$)/;
  const sem = rotas.filter((r) => !r.redirect && !fora.test(r.caminho) && !itemAtivo(modulos, r.caminho.replace(/\$\w+/g, "abc"))).map((r) => r.caminho);
  assert.deepEqual(sem, []);
});

test("o módulo aceso nos endereços que enganam: telas de detalhe, rotas de outro prefixo e o parâmetro da aba", () => {
  const casos = [
    ["/", {}, "inicio"],
    ["/notificacoes", {}, "inicio"],
    ["/itens/produtos/abc", {}, "cadastros:Produtos"],
    ["/itens/promocoes", {}, "marketing:Promoções e cupons"],
    ["/estoque/compras-produtos/abc/editar", {}, "compras:Compras de produtos"],
    ["/fiscal/notas-compras/abc", {}, "compras:Notas de compras"],
    ["/fiscal/nfe/abc", {}, "fiscal:Notas de produtos (NF-e)"],
    ["/relatorios/logs/acessos", {}, "config:Logs do sistema"],
    ["/relatorios/cadastros/clientes", {}, "relatorios:Relatórios de cadastros"],
    ["/relatorios/cadastros/aniversariantes", {}, "agenda:Aniversariantes"],
    ["/configuracoes/integracoes", {}, "config:Integrações"],
    ["/cadastros/carteira", {}, "vendas:Carteira e territórios"],
    ["/vendas", { page: 2 }, "vendas:Vendas"],
    ["/vendas/abc", {}, "vendas:Vendas"],
    ["/vendas/auxiliares", {}, "vendas:Configurações de vendas"],
    ["/vendas/auxiliares", { aba: "canais" }, "vendas:Configurações de vendas"],
    ["/vendas/auxiliares", { aba: "metas" }, "vendas:Metas de vendas"],
    ["/financeiro/conciliacao/abc", {}, "financeiro:Conciliação bancária"],
    ["/financeiro/boletos/remessa", {}, "financeiro:Exportar remessa"],
  ];
  assert.deepEqual(casos.map(([to, search]) => chave(to, search)), casos.map((c) => c[2]));
});

test("o Ctrl K acha pelo nome antigo, pelo sinônimo e sem acento", () => {
  const nomes = (q) => buscarNoMenu(modulos, q).map((a) => `${a.modulo.id}:${nomeCompleto(a.item)}`);
  assert.equal(nomes("contas a pagar")[0], "financeiro:Contas a pagar");
  assert.ok(nomes("itens").includes("cadastros:Produtos"));
  assert.ok(nomes("opcoes auxiliares").includes("financeiro:Contas, plano e categorias"));
  assert.ok(nomes("opções auxiliares").includes("compras:Configurações de compras"));
  assert.ok(nomes("configurar compras").includes("compras:Configurações de compras"));
  assert.ok(nomes("conferir").includes("estoque:Contagens"));
  assert.equal(nomes("boletos bancários")[0], "financeiro:Boletos emitidos");
  assert.ok(nomes("canais de venda").includes("canais:Canais conectados"));
  assert.ok(nomes("estoque cotações").includes("compras:Cotações") || nomes("cotações")[0] === "compras:Cotações");
  assert.deepEqual(nomes("   "), []);
  assert.deepEqual(nomes("xyzzy"), []);
});

test("sem permissão, o grupo e o módulo somem; o nome antigo não mostra o que a pessoa não abre", () => {
  const so = (...perms) => (p) => p.split("|").some((a) => perms.includes(a));
  const visiveis = (can) => modulos.filter((m) => moduloVisivel(can, m));
  const cad = visiveis(so("cadastros.clientes.ver"));
  assert.deepEqual(cad.map((m) => m.id), ["inicio", "cadastros", "config"]);
  assert.deepEqual(gruposVisiveis(so("cadastros.clientes.ver"), cad[1]).map((g) => g.titulo), ["Pessoas e empresas"]);
  // «Retorno sobre investimento» pede duas permissões
  const roi = (can) => visiveis(can).flatMap((m) => gruposVisiveis(can, m).flatMap((g) => g.itens)).some((s) => s.to === "/relatorios/roi");
  assert.equal(roi(so("relatorios.custos.ver")), false);
  assert.equal(roi(so("relatorios.custos.ver", "relatorios.vendas.ver")), true);
});

test("o submenu usa uma coluna nos módulos pequenos e no máximo três", () => {
  const colunas = Object.fromEntries(modulos.filter((m) => m.grupos).map((m) => [m.id, colunasDoMenu(m.grupos)]));
  assert.equal(colunas.agenda, 1);
  assert.equal(colunas.marketing, 1);
  assert.equal(colunas.financeiro, 3);
  assert.equal(colunas.config, 3);
  assert.ok(Object.values(colunas).every((n) => n >= 1 && n <= 3));
});
