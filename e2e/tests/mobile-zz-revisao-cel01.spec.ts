// Spec TEMPORÁRIO de revisão (CEL-01): só observa e imprime. Não entra no branch.
import { expect, test } from "@playwright/test";
import { cadastrarEmpresa, emailsUnicos, entrar, SENHA } from "./helpers/empresa";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const PWA = process.env.E2E_PWA_URL;
const assentar = (p: import("@playwright/test").Page) => p.waitForFunction(() => document.body.innerText.length > 0 && !document.querySelector(".spinner"), null, { timeout: 15000 }).catch(() => console.log("REV tela ainda carregando"));

test("revisão CEL-01: Clientes sem sinal e Ler código de conta só de campo", async ({ browser }, info) => {
  test.skip(!perfil(info).celular, "só no celular");
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const gerar = emailsUnicos("revcel", info);
  const admin = gerar("admin");
  const ctxA = await contextoDoPerfil(browser, info);
  const a = await ctxA.newPage();
  await cadastrarEmpresa(a, `Revisão CEL ${Date.now().toString(36)}`, admin, { nome: "Admin Revisão" });
  const login = await a.request.post("/v1/auth/login", { data: { email: admin, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const loja = (await (await a.request.get("/v1/lojas", { headers: h })).json())[0].id;
  const pessoa = async (id: string, permissoes: string[]) => {
    const email = gerar(id);
    const grupo = await (await a.request.post("/v1/grupos-acesso", { headers: h, data: { nome: `Rev ${id}`, permissoes } })).json();
    const f = await a.request.post("/v1/funcionarios", { headers: h, data: { nome: `Pessoa ${id}`, email, lojas: [loja], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } } });
    expect(f.ok(), await f.text()).toBeTruthy();
    return { email, grupoId: grupo.id as string };
  };
  const vendedor = await pessoa("vendedor", ["vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.ver", "vendas.vendas.criar", "cadastros.clientes.ver", "itens.produtos.ver", "rotas.visitar"]);
  const estoque = await pessoa("estoque", ["itens.produtos.ver", "estoque.contagens.ver", "estoque.contagens.contar"]);
  const prod = await a.request.post("/v1/produtos", { headers: h, data: { nome: "Arroz Revisão", custo: "10,00", codigo_barras: "7891234567895", lojas: [{ loja_id: loja, atual: "8" }] } });
  console.log("REV produto", prod.status());
  const regra = await a.request.put(`/v1/acesso/grupos/${estoque.grupoId}/contexto`, { headers: h, data: { apps: ["campo"] } });
  console.log("REV contexto campo", regra.status(), (await regra.text()).slice(0, 200));

  // 1. conta só de campo: «Ler código» da barra
  {
    const ctx = await contextoDoPerfil(browser, info);
    const p = await ctx.newPage();
    p.on("response", (r) => {
      if (r.url().includes("/v1/produtos")) console.log("REV resposta", r.status(), r.url().replace(/^https?:\/\/[^/]+/, ""));
    });
    await entrar(p, estoque.email, { aguardarSaida: true });
    await expect(p.locator(".cs-base .cel-barra")).toBeVisible();
    await assentar(p);
    console.log("REV campo url", p.url().replace(/^https?:\/\/[^/]+/, ""));
    console.log("REV campo barra", JSON.stringify(await p.locator(".cs-base .cel-lugar-nome").allTextContents()));
    const ler = p.locator(".cs-base .cel-lugar", { hasText: "Ler código" });
    if (await ler.count()) {
      await ler.tap();
      const tela = p.getByTestId("leitor-celular");
      await tela.locator(".cel-leitor-digitar input").fill("7891234567895");
      await tela.locator(".cel-leitor-digitar input").press("Enter");
      await expect(tela.locator(".cel-leitor-resultado")).toHaveText(/\S/, { timeout: 15000 });
      console.log("REV campo resultado", JSON.stringify(await tela.locator(".cel-leitor-resultado").innerText()));
    }
    await ctx.close();
  }

  // 2. vendedor sem sinal toca em «Clientes»
  {
    console.log("REV PWA", PWA ? "definida" : "ausente");
    const ctx = await contextoDoPerfil(browser, info, PWA ? { baseURL: PWA } : {});
    const p = await ctx.newPage();
    await entrar(p, vendedor.email, { aguardarSaida: true });
    await p.goto("/campo/hoje");
    await expect(p.locator(".cs-base .cel-barra")).toBeVisible();
    if (PWA) {
      await p.evaluate(() => navigator.serviceWorker.ready.then(() => true));
      await expect.poll(() => p.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
    }
    await assentar(p);
    console.log("REV barra vendedor", JSON.stringify(await p.locator(".cs-base .cel-lugar-nome").allTextContents()));
    await ctx.setOffline(true);
    await p.locator(".cs-base .cel-lugar", { hasText: "Clientes" }).tap();
    await p.waitForURL(/cadastros\/clientes/, { timeout: 15000 }).catch(() => console.log("REV endereço não mudou"));
    await assentar(p);
    const resumo = () => p.evaluate(() => ({ url: location.pathname, barra: document.querySelectorAll(".cel-barra").length, texto: document.body.innerText.replace(/\s+/g, " ").slice(0, 400) })).catch((e) => ({ erro: String(e).slice(0, 200) }));
    console.log("REV sem sinal", JSON.stringify(await resumo()));
    await p.goBack().catch((e) => console.log("REV voltar falhou", String(e).slice(0, 200)));
    await assentar(p);
    console.log("REV depois do voltar", JSON.stringify(await resumo()));
    await ctx.close();
  }
  await ctxA.close();
});
