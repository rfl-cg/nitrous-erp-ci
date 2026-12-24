import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { convidarEAceitarContador } from "./helpers/contador";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { assentar } from "./helpers/esperas";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// Sonda da revisão 57: só fotografa e registra medidas. O último teste reprova de propósito para o relatório subir.

async function largura(page: Page, info: TestInfo) {
  if (info.project.name === "desktop") await page.setViewportSize({ width: 1366, height: 768 }); // toque:ok sonda de revisão
}

async function foto(page: Page, info: TestInfo, nome: string, alvo?: Locator) {
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await assentar(page);
    const body = alvo ? await alvo.screenshot() : await page.screenshot({ fullPage: true });
    await info.attach(`${info.project.name}-${tema}-${nome}`, { body, contentType: "image/png" });
  }
  let sobra = "nenhuma";
  try {
    await semRolagemLateral(page, { mensagem: nome });
  } catch (e) {
    sobra = String(e).slice(0, 300);
  }
  console.log(`SONDA ${info.project.name} ${nome}: rolagem lateral=${sobra}`);
}

async function medir(info: TestInfo, nome: string, l: Locator) {
  for (const el of await l.all()) {
    const c = await el.boundingBox();
    console.log(`SONDA ${info.project.name} ${nome}: «${((await el.textContent()) ?? "").trim().slice(0, 40)}» ${c?.width.toFixed(0)}x${c?.height.toFixed(0)}`);
  }
}

test("sonda anexos da pendência", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "sondac", empresa: "Sonda Contab", nome: "Dono Sonda", base }, info);
  const { ct, ctx } = await convidarEAceitarContador(page, request, browser, info, { email: api.email, senha: SENHA, emailContador: emailUnico("contador-sonda", info) });
  try {
    await largura(ct, info);
    await ct.getByTestId("carteira-empresa").first().getByRole("button", { name: "Abrir empresa" }).click();
    await ct.getByTestId("aba-pendencias").click();
    await ct.getByTestId("pend-titulo").fill("Enviar o comprovante da compra de material de escritório do mês");
    await ct.getByTestId("pend-enviar").click();
    const pend = ct.getByTestId("pend-item");
    await expect(pend).toHaveCount(1);
    for (const nome of ["modelo.pdf", "comprovante-com-um-nome-bem-comprido-para-conferir-a-quebra-de-linha-na-tela-do-celular.pdf"]) {
      await pend.getByLabel("Arquivo do anexo").setInputFiles({ name: nome, mimeType: "application/pdf", buffer: Buffer.from("%PDF-1.4 x") });
      await expect(pend.getByRole("button", { name: nome })).toBeVisible();
    }
    await medir(info, "portal anexo", pend.locator(".mini-list .btn"));
    await medir(info, "portal adicionar", pend.getByRole("button", { name: "Adicionar anexo" }));
    await foto(ct, info, "portal-pendencia", pend);
    await largura(page, info);
    await page.goto("/configuracoes/contabilidade");
    const emp = page.getByTestId("contab-pendencias");
    await expect(emp.getByRole("button", { name: "modelo.pdf" })).toBeVisible();
    await medir(info, "empresa anexo", emp.locator(".mini-list .btn"));
    await medir(info, "empresa adicionar", emp.getByRole("button", { name: "Adicionar anexo" }));
    await foto(page, info, "empresa-pendencia", emp);
  } finally {
    await ctx.close();
  }
});

test("sonda anexos da venda", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "sondav", empresa: "Sonda Venda", nome: "Dono Sonda", base }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  const cli = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Sonda", documento: "52998224725" });
  const p = await api.post("/produtos", { nome: "Furadeira", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, atual: "50" }] });
  const venda = await api.post("/vendas", { cliente_id: cli.id, data: hoje(), itens: [{ item_id: p.id, quantidade: "1" }] }); // data-real: sonda de revisão
  await entrar(page, api.email, { exato: true, titulo: "Dono" });
  await largura(page, info);
  await page.goto(`/vendas/${venda.id}`);
  const lista = page.locator("ul.lista-anexos");
  for (const nome of ["nota.pdf", "comprovante-com-um-nome-bem-comprido-para-conferir-a-quebra-de-linha-na-tela-do-celular.pdf"]) {
    await page.getByLabel("Arquivo do anexo").setInputFiles({ name: nome, mimeType: "application/pdf", buffer: Buffer.from("%PDF-1.4 x") });
    await expect(lista.getByRole("button", { name: nome, exact: true })).toBeVisible();
  }
  await medir(info, "venda anexo", lista.locator(".btn"));
  await medir(info, "venda excluir", lista.locator(".icon-btn"));
  await foto(page, info, "venda-anexos", lista.locator(".."));
});

test("sonda trocar credenciais", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const api = await empresaPorApi(request, { prefixo: "sondaj", empresa: "Sonda Jadlog", nome: "Operador Sonda", cnpj: "11222333000181", base }, info);
  await api.post("/integracoes/provedores/jadlog/conexoes", { campos: { token: "e2e-jadlog-token", cnpj: "11222333000181" } });
  await entrar(page, api.email, { exato: true, titulo: "Operador" });
  await largura(page, info);
  await page.goto("/configuracoes/integracoes?app=jadlog");
  const gaveta = page.getByRole("dialog", { name: /Integração Jadlog/ }).or(page.getByRole("complementary", { name: /Integração Jadlog/ }));
  await gaveta.getByRole("tab", { name: "Conexão" }).click();
  await expect(gaveta.getByTestId("int-trocar-credenciais")).toBeVisible();
  await medir(info, "conexao botoes", gaveta.locator(".int-acoes .btn"));
  await foto(page, info, "integracao-conexao", gaveta);
  await gaveta.getByTestId("int-trocar-credenciais").click();
  await assentar(page);
  const campo = gaveta.locator(".int-form input").first();
  console.log(`SONDA ${info.project.name} trocar: campo visivel=${await campo.evaluate((el) => { const r = el.getBoundingClientRect(); return r.top >= 0 && r.bottom <= window.innerHeight; })} foco=${await campo.evaluate((el) => el === document.activeElement)}`);
  await info.attach(`${info.project.name}-light-integracao-trocar`, { body: await page.screenshot(), contentType: "image/png" });
});

test("sonda: sobe o relatório", () => {
  expect("SONDA").toBe("fim");
});
