import { expect, test, type Locator, type Page, type TestInfo } from "@playwright/test";
import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { convidarEAceitarContador } from "./helpers/contador";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, semRolagemLateral } from "./helpers/layout";
import { configFiscal } from "./helpers/nfse";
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

test("sonda danfe com garantia", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "sondag", empresa: "Sonda Garantia", nome: "Dono Sonda", base }, info);
  const lojas = await api.get("/lojas");
  const unidades = await api.get("/unidades");
  await api.put("/fiscal/config", { ...configFiscal("Sonda Garantia Ltda", "Sonda Garantia"), csc: "12345678901234567890123456789012" });
  const cli = await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Sonda", documento: "52998224725" });
  const prods: string[] = [];
  for (let i = 0; i < 26; i++) {
    const p = await api.post("/produtos", { nome: `Furadeira de impacto profissional com maleta e jogo de brocas modelo ${i + 1}`, unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", garantia_meses: 12, lojas: [{ loja_id: lojas[0].id, atual: "50" }] });
    prods.push(p.id);
  }
  await entrar(page, api.email, { exato: true, titulo: "Dono" });
  await largura(page, info);
  const cab = api.cabecalho;
  for (const n of [2, 10, 14, 18, 22, 26]) {
    const venda = await api.post("/vendas", { cliente_id: cli.id, data: hoje(), itens: prods.slice(0, n).map((id) => ({ item_id: id, quantidade: "1" })) }); // data-real: sonda de revisão
    const nfe = await api.post("/fiscal/nfe/de-venda", { pedido_id: venda.id });
    const pdf = await request.get(`${base}/v1/fiscal/nfe/${nfe.id}/danfe/pdf`, { headers: cab });
    await info.attach(`${info.project.name}-nfe-${n}itens.pdf`, { body: await pdf.body(), contentType: "application/pdf" });
    if (n === 2) {
      await page.goto(`/imprimir/danfe?modelo=55&ids=${nfe.id}`);
      await expect(page.getByTestId("danfe-garantia")).toBeVisible();
      await foto(page, info, "danfe55");
      const v2 = await api.post("/vendas", { cliente_id: cli.id, data: hoje(), itens: prods.slice(0, 2).map((id) => ({ item_id: id, quantidade: "1" })) }); // data-real: sonda de revisão
      try {
        const nfce = await api.post("/fiscal/nfce/de-venda", { pedido_id: v2.id });
        const p65 = await request.get(`${base}/v1/fiscal/nfce/${nfce.id}/danfe/pdf`, { headers: cab });
        await info.attach(`${info.project.name}-nfce.pdf`, { body: await p65.body(), contentType: "application/pdf" });
        await page.goto(`/imprimir/danfe?modelo=65&ids=${nfce.id}`);
        await expect(page.getByTestId("danfe-garantia")).toBeVisible();
        await foto(page, info, "danfe65");
      } catch (e) {
        console.log(`SONDA nfce: ${String(e).slice(0, 300)}`);
      }
    }
  }
});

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

test("sonda capacidades em compat e explicação velha", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const api = await empresaPorApi(request, { prefixo: "sondap", empresa: "Sonda Acesso", nome: "Gestora Sonda", base }, info);
  const catalogo = (await api.get("/permissoes")) as { itens: { chave: string }[] }[];
  const chaves = catalogo.flatMap((m) => m.itens.map((i) => i.chave));
  const excluir = chaves.find((c) => c.endsWith(".excluir"))!;
  const ver = excluir.replace(/excluir$/, "ver");
  const grupo = await api.post("/grupos-acesso", { nome: "Caixa sonda", permissoes: [ver, excluir] });
  const rest = await api.post("/grupos-acesso", { nome: "Sem exclusão sonda", tipo: "restricao", permissoes: [], negadas: [excluir] });
  const lojaId = (await api.get("/lojas"))[0].id;
  const email = emailUnico("pessoa-sonda", info);
  await api.post("/funcionarios", { nome: "Pessoa Sonda", email, lojas: [lojaId], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const pessoa = ((await api.get("/acesso/pessoas?por_pagina=50")) as any);
  const lista = Array.isArray(pessoa) ? pessoa : (pessoa.itens ?? pessoa.dados ?? pessoa.data);
  const pid = lista.find((x: any) => x.email === email).id;
  await api.put(`/acesso/pessoas/${pid}/grupos`, { grupos: [{ grupo_id: rest.id }] });

  await entrar(page, api.email, { exato: true, titulo: "Gestora" });
  await largura(page, info);
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Pessoas" }).click();
  await page.getByTestId(`pessoa-${email}`).getByRole("button", { name: "Acesso", exact: true }).click();
  const modal = page.getByTestId("acesso-pessoa-modal");
  await modal.getByTestId("ap-efetivo-busca").fill(ver);
  await modal.getByTestId(`ap-efetivo-${ver}-porque`).click();
  await expect(modal.getByTestId(`ap-porque-${ver}`)).toBeVisible();
  console.log(`SONDA ${info.project.name} porque antes: ${await modal.getByTestId(`ap-porque-${ver}`).innerText()}`);
  await modal.getByTestId("ap-ajuste-adicionar").click();
  await modal.getByTestId("ap-ajuste-0-acao").selectOption(ver);
  await modal.getByTestId("ap-ajuste-0-efeito-desliga").click();
  await modal.getByTestId("ap-ajuste-0-motivo").fill("Sonda");
  await modal.getByTestId("ap-ajustes-salvar").click();
  await expect(modal.getByTestId(`ap-efetivo-${ver}`)).toContainText("ajuste: desliga");
  await assentar(page);
  console.log(`SONDA ${info.project.name} linha depois: ${await modal.getByTestId(`ap-efetivo-${ver}`).innerText()}`);
  await modal.getByTestId("ap-efetivo-busca").fill("excluir");
  await modal.getByTestId(`ap-efetivo-${excluir}-porque`).click();
  await expect(modal.getByTestId(`ap-porque-${excluir}`)).toBeVisible();
  await foto(page, info, "capacidades-outra", modal.getByTestId("ap-efetivo").getByTestId(`ap-efetivo-${excluir}`));

  const ctx = await contextoDoPerfil(browser, info);
  const dela = await ctx.newPage();
  await entrar(dela, email, { exato: true, aguardarSaida: true });
  await largura(dela, info);
  await dela.goto("/configuracoes/seguranca?aba=sessoes");
  const meu = dela.getByTestId("meu-acesso");
  await expect(meu.getByTestId("meu-acesso-modulo").first()).toBeVisible();
  await foto(dela, info, "meu-acesso-fechado", meu);
  await meu.getByTestId("meu-acesso-busca").fill(excluir);
  console.log(`SONDA ${info.project.name} meu acesso linha: ${await meu.getByTestId(`ap-efetivo-${excluir}`).innerText()}`);
  await meu.getByTestId(`ap-efetivo-${excluir}-porque`).click();
  await expect(meu.getByTestId(`ap-porque-${excluir}`)).toBeVisible();
  console.log(`SONDA ${info.project.name} meu acesso porque: ${await meu.getByTestId(`ap-porque-${excluir}`).innerText()}`);
  await foto(dela, info, "meu-acesso-linha", meu);
  await ctx.close();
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
  await foto(page, info, "integracao-trocar", gaveta);
});

test("sonda: sobe o relatório", () => {
  expect("SONDA").toBe("fim");
});
