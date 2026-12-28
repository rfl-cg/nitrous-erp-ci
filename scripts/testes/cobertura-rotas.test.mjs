import test from "node:test";
import assert from "node:assert/strict";
import { rotasDoRouter, caminhosDoSpec, cobertura, lerExcecoes, analisar, destinosDoDock, suspeitasDeDigitacao } from "../cobertura-rotas.mjs";

const router = `
const a = createRoute({ getParentRoute: () => app, path: "/login", component: X });
const b = createRoute({ getParentRoute: () => app, path: "/fiscal", beforeLoad: () => { throw redirect({ to: "/fiscal/nfe" }); } });
const c = (["clientes", "fornecedores"] as T[]).flatMap((rota) => {
  const l = createRoute({ getParentRoute: () => app, path: \`/cadastros/\${rota}\`, component: X });
  const f = createRoute({ getParentRoute: () => app, path: \`/cadastros/\${rota}/$id/editar\`, component: X });
  return [l, f];
});
const d = ([55, 65] as const).flatMap((modelo) => {
  const base = modelo === 55 ? "/fiscal/nfe" : "/fiscal/nfce";
  return [createRoute({ getParentRoute: () => app, path: base, component: X }), createRoute({ getParentRoute: () => app, path: \`\${base}/$id\`, component: X })];
});
const campo = createRoute({ getParentRoute: () => root, path: "/campo", component: L });
const e = [createRoute({ getParentRoute: () => campo, path: "/", component: X }), createRoute({ getParentRoute: () => campo, path: "/rota", component: X })];
`;

test("rotas: literais, laços, const condicional, redirects e prefixo /campo", () => {
  const r = rotasDoRouter(router);
  const ls = r.map((x) => x.caminho);
  for (const esperado of ["/login", "/cadastros/clientes", "/cadastros/fornecedores/$id/editar", "/fiscal/nfe", "/fiscal/nfce/$id", "/campo", "/campo/rota"]) assert.ok(ls.includes(esperado), esperado);
  assert.equal(r.find((x) => x.caminho === "/fiscal").redirect, true);
  assert.equal(r.find((x) => x.caminho === "/login").redirect, false);
});

test("spec: goto, template, concatenação, toHaveURL; ignora API", () => {
  const m = caminhosDoSpec(`
    await page.goto("/financeiro/boletos?x=1");
    await page.goto(\`/cadastros/\${rota}/novo\`);
    await page.goto("/vendas/" + id);
    await page.request.get("/v1/pedidos");
    await expect(page).toHaveURL(/\\/financeiro\\/boletos\\/remessa$/);
  `);
  assert.equal(m.get("/financeiro/boletos").goto, true);
  assert.ok(m.has("/cadastros/$x/novo"));
  assert.ok(m.has("/vendas/$x"));
  assert.ok(m.has("/financeiro/boletos/remessa"));
  assert.ok(![...m.keys()].some((k) => k.startsWith("/v1")));
});

test("cobertura: prefere a rota estática e casa parâmetro", () => {
  const rotas = ["/relatorios/personalizados", "/relatorios/$grupo", "/cadastros/clientes", "/vendas/$id", "/vendas/devolucoes"];
  const c = cobertura(rotas, new Map([["/relatorios/personalizados", { goto: false }], ["/vendas/$x", { goto: false }]]));
  assert.ok(c.has("/relatorios/personalizados") && !c.has("/relatorios/$grupo"));
  assert.ok(c.has("/vendas/$id") && !c.has("/vendas/devolucoes"));
  assert.ok(!c.has("/cadastros/clientes"));
});

test("exceções e análise", () => {
  const exc = lerExcecoes("# c\n/login | motivo | com barra\n\n");
  assert.equal(exc.get("/login"), "motivo | com barra");
  const r = analisar({ routerSrc: router, modulesSrc: 'to: "/login", to: "/inexistente"', specs: ['goto("/campo/rota")'], excecoes: new Map([["/login", "x"]]) });
  assert.equal(r.cobertas, 1);
  assert.ok(r.excepcionadas.includes("/login") && !r.descobertas.includes("/login"));
  assert.deepEqual(r.dockSemRota, ["/inexistente"]);
  assert.deepEqual(destinosDoDock('{ to: "/a" }, { to: "/b" }'), ["/a", "/b"]);
});

test("chamadas de API não contam como abertura de tela", () => {
  const m = caminhosDoSpec(`
    await page.request.post("/orcamentos", {});
    await api.get("/financeiro/contas-a-receber");
    await chamar("POST", "/fiscal/nfe/de-venda", {});
    await page.goto("/vendas");
  `);
  assert.deepEqual([...m.keys()], ["/vendas"]);
});

test("curinga: lista literal no spec expande; sem lista fica só via curinga", () => {
  const rotas = ["/cadastros/clientes/novo", "/cadastros/fornecedores/novo", "/cadastros/transportadoras/novo"];
  const m = caminhosDoSpec('for (const rota of ["clientes", "fornecedores"]) { await page.goto(`/cadastros/${rota}/novo`); }\nawait page.goto(`/cadastros/${outra}/novo`);');
  assert.ok(m.has("/cadastros/clientes/novo") && m.has("/cadastros/fornecedores/novo"));
  const c = cobertura(rotas, m);
  assert.deepEqual([...c].sort(), ["/cadastros/clientes/novo", "/cadastros/fornecedores/novo"]);
  assert.deepEqual(c.soCuringa, ["/cadastros/transportadoras/novo"]);
});

test("sanidade: path que não vira rota é reportado", () => {
  const r = rotasDoRouter('createRoute({ path: `/x/${desconhecida}` }); createRoute({ path: "/ok" });');
  assert.equal(r.matches, 2);
  assert.deepEqual(r.vazios, ["/x/${desconhecida}"]);
  assert.deepEqual(r.map((x) => x.caminho), ["/ok"]);
});

test("suspeita de digitação: palavra no lugar do id", () => {
  const rotas = ["/fiscal/nfse", "/fiscal/nfse/$id", "/fiscal/nfse/configuracoes", "/relatorios/$grupo/$id"];
  const m = caminhosDoSpec('goto("/fiscal/nfse/config"); goto("/fiscal/nfse/configuracoes"); goto("/relatorios/vendas/abc");');
  assert.deepEqual(suspeitasDeDigitacao(rotas, m).map((x) => x.caminho), ["/fiscal/nfse/config"]);
});
