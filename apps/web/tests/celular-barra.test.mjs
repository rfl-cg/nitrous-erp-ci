import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { rotasDoRouter } from "../../../scripts/cobertura-rotas.mjs";
import { barraDe, CRIAR_NA_TELA, CRIAR_NOVO, criacaoDaTela, lugarAtivo, modulosDoMenu, PERM_ENTREGAR, PERM_VENDER, perfilDe } from "../src/shell/celular/barra-regras.ts";
import { modulos } from "../src/shell/modules.ts";

// CEL-01: a barra de baixo do celular para cada tipo de pessoa. A regra olha só as permissões.

const com = (...perms) => {
  const tem = new Set(perms);
  return (p) => tem.has("*") || p.split("|").some((x) => tem.has(x));
};
const dono = com("*");
const vendedor = com("vendas.vendas.ver", "vendas.vendas.criar", "vendas.orcamentos.criar", "cadastros.clientes.ver", "cadastros.clientes.criar", "rotas.visitar");
const financeiro = com("financeiro.pagar.ver", "financeiro.pagar.criar", "financeiro.receber.ver", "financeiro.receber.criar", "cadastros.clientes.ver");
const estoquista = com("itens.produtos.ver", "estoque.contagens.ver", "estoque.contagens.contar", "estoque.ajustes.criar");
const entregador = com("vendas.entregas.editar", "vendas.entregas.ver", "agenda.ver", "itens.produtos.ver", "cadastros.clientes.ver");

const barra = (can, caminho = "/", extra = {}) => barraDe({ pessoa: { can, ...extra }, modulos, caminho, podeCriar: CRIAR_NOVO.some((a) => can(a.perm)) });
const ids = (b) => b.lugares.map((l) => l.id);
const rotulos = (b) => b.lugares.map((l) => l.rotulo);

test("as cinco barras do desenho", () => {
  assert.deepEqual(rotulos(barra(dono)), ["Início", "Vendas", "Novo", "Financeiro", "Menu"]);
  assert.deepEqual(rotulos(barra(vendedor)), ["Hoje", "Clientes", "Vender", "Pedidos", "Menu"]);
  assert.deepEqual(rotulos(barra(financeiro, "/financeiro/contas-a-pagar")), ["Início", "A pagar", "Nova conta", "A receber", "Menu"]);
  assert.deepEqual(rotulos(barra(estoquista)), ["Início", "Produtos", "Ler código", "Contagens", "Menu"]);
  assert.deepEqual(rotulos(barra(entregador)), ["Hoje", "Entregas", "Ler código", "Clientes", "Menu"]);
  assert.deepEqual([dono, vendedor, financeiro, estoquista, entregador].map((can) => perfilDe({ can })), ["dono", "vendedor", "financeiro", "estoque", "entregador"]);
});

test("o botão do meio cria o que está na tela; no Início abre «Criar novo»", () => {
  const meio = (can, caminho) => barra(can, caminho).lugares.find((l) => l.destaque);
  assert.equal(meio(dono, "/").acao, "criar");
  assert.deepEqual([meio(dono, "/agenda").rotulo, meio(dono, "/agenda").to, meio(dono, "/agenda").busca], ["Novo item", "/agenda", { novo: "1" }]);
  assert.deepEqual([meio(dono, "/vendas").rotulo, meio(dono, "/vendas").to], ["Nova venda", "/vendas/novo"]);
  assert.deepEqual([meio(dono, "/financeiro/boletos").rotulo, meio(dono, "/financeiro/boletos").to], ["Remessa", "/financeiro/boletos/remessa"]);
  assert.equal(meio(dono, "/financeiro/boletos/remessa").acao, "criar", "remessa não mostra o botão de remessa de novo");
  assert.equal(meio(dono, "/vendas/entregas").acao, "criar", "«entregas» não é uma venda");
  assert.equal(meio(dono, "/cadastros/clientes/0198c0de-0000-7000-8000-000000000001").rotulo, "Novo cliente");
  assert.equal(meio(vendedor, "/cadastros/clientes").rotulo, "Vender", "para o vendedor o meio é sempre Vender");
  assert.equal(criacaoDaTela("/vendas", com("vendas.vendas.ver")), null, "sem permissão não há o que criar");
});

test("grupos fora do padrão: um módulo só, dois módulos e nenhum", () => {
  const marketing = com("marketing.campanhas.ver");
  assert.equal(perfilDe({ can: marketing }), "outro");
  const um = barra(marketing);
  assert.equal(um.lugares.length, 3);
  assert.equal(um.lugares[1].modulo, "marketing");
  const nada = barra(com());
  assert.deepEqual(ids(nada), ["inicio", "menu"]);
  const dois = barra(com("marketing.campanhas.ver", "fiscal.notas.ver"));
  assert.deepEqual(dois.lugares.filter((l) => l.modulo).map((l) => l.modulo), ["fiscal", "marketing"], "na ordem do menu");
});

test("só o Modo vendedor: nada leva às telas do ERP nem cria no ERP", () => {
  const contador = com("estoque.contagens.contar");
  const b = barra(contador, "/campo/contagem", { soCampo: true });
  assert.deepEqual(b.lugares.map((l) => l.to ?? l.acao), ["/campo/contagem", "menu"]);
  const soVende = barra(vendedor, "/campo", { soCampo: true });
  assert.deepEqual(ids(soVende), ["hoje", "vender", "pedidos", "menu"]);
  // «Ler código» consulta o cadastro de produtos, que essa conta não alcança: some, mesmo com a permissão de ver produtos
  assert.deepEqual(barra(estoquista, "/campo/contagem", { soCampo: true }).lugares.map((l) => l.to ?? l.acao), ["/campo/contagem", "menu"]);
  assert.deepEqual(barra(entregador, "/campo/entregas", { soCampo: true }).lugares.map((l) => l.to ?? l.acao), ["/campo/hoje", "/campo/entregas", "menu"]);
});

test("o lugar aceso", () => {
  const aceso = (can, caminho, modulo) => lugarAtivo(barra(can, caminho).lugares, caminho, modulo);
  assert.equal(aceso(dono, "/", "inicio"), "inicio");
  assert.equal(aceso(dono, "/financeiro/dre", "financeiro"), "financeiro");
  assert.equal(aceso(dono, "/orcamentos", "vendas"), "vendas");
  assert.equal(aceso(dono, "/cadastros/clientes", "cadastros"), "menu");
  assert.equal(aceso(vendedor, "/campo"), "vender");
  assert.equal(aceso(vendedor, "/campo/rascunhos"), "pedidos");
  assert.equal(aceso(vendedor, "/campo/hoje"), "hoje");
});

test("o Menu mostra os módulos da pessoa, sem o Início", () => {
  assert.equal(modulosDoMenu(dono, modulos).length, modulos.length - 1);
  assert.deepEqual(modulosDoMenu(com(), modulos).map((m) => m.id), ["config"]);
});

test("todo destino da barra e do «Criar novo» existe no roteador, e as chaves são as do Modo vendedor", () => {
  const rotas = new Set(rotasDoRouter(readFileSync(new URL("../src/router.tsx", import.meta.url), "utf8")).map((r) => r.caminho));
  const destinos = [...CRIAR_NOVO.map((a) => a.to), ...CRIAR_NA_TELA.flatMap((c) => [c.to, c.em])];
  for (const can of [dono, vendedor, financeiro, estoquista, entregador]) for (const l of barra(can).lugares) if (l.to) destinos.push(l.to);
  assert.deepEqual([...new Set(destinos)].filter((to) => !rotas.has(to)), []);
  const modoCampo = readFileSync(new URL("../src/shell/modo-campo.ts", import.meta.url), "utf8");
  assert.ok(modoCampo.includes(`PERM_CAMPO = "${PERM_VENDER}"`));
  assert.ok(modoCampo.includes(`PERM_ENTREGAS = "${PERM_ENTREGAR}"`));
});
