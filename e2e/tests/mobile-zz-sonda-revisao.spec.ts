import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { entrar } from "./helpers/empresa";
import { assentar } from "./helpers/esperas";
import { aplicarTema, medirLayout } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// SONDA DE REVISÃO (descartável, não entra no produto): fotografa as telas com linha de produto que o spec do pacote não cobre e mede
// estouro. Reprova de propósito no fim para o relatório subir com as capturas.

const PNG = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");
const LONGO = "Cadeira de escritório ergonômica com apoio lombar ajustável e braços reguláveis em couro sintético preto";
const COLADO = "Parafusadeiradeimpactobrushlesssemfiocomduasbateriasecarregadorbivolt";

test("sonda da revisão: telas com linha de produto", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.outro(900_000));
  const api = await empresaPorApi(request, { prefixo: "sonda", empresa: "Sonda Revisao E2E", nome: "Dono Sonda", base }, info);
  const { email, get, post, put, cabecalho } = api;
  const problemas: string[] = [];
  const passo = async (nome: string, f: () => Promise<void>) => {
    try {
      await f();
    } catch (e) {
      problemas.push(`${nome}: PASSO FALHOU ${String(e).split("\n").slice(0, 4).join(" | ")}`);
      await info.attach(`FALHA-${nome}`, { body: await page.screenshot({ type: "jpeg", quality: 60 }), contentType: "image/jpeg" });
    }
  };
  const foto = async (nome: string, alvo?: string) => {
    await assentar(page);
    if (alvo) await page.locator(alvo).first().scrollIntoViewIfNeeded().catch(() => undefined);
    const temas = page.viewportSize()!.width <= 374 ? ["light", "dark"] : ["light"];
    for (const tema of temas) {
      await aplicarTema(page, tema);
      await info.attach(`${nome}--${info.project.name}--${tema}`, { body: await page.screenshot({ type: "jpeg", quality: 60, scale: "css" }), contentType: "image/jpeg" });
    }
    await aplicarTema(page, "light");
    for (const p of await medirLayout(page).catch(() => [])) problemas.push(`${nome}: ${p}`);
    const cortes = await page.evaluate(() =>
      [...document.querySelectorAll(".lp-col dt, .lp-col dd, .lp-nome")]
        .filter((e) => (e as HTMLElement).offsetParent && !e.classList.contains("lp-nome") && (e.scrollWidth - e.clientWidth > 1 || e.getBoundingClientRect().right > document.documentElement.clientWidth + 1))
        .map((e) => e.textContent ?? ""),
    );
    if (cortes.length) problemas.push(`${nome}: número/título cortado: ${cortes.join(" ; ")}`);
    const fora = await page.evaluate(() =>
      [...document.querySelectorAll(".cp-foto")]
        .filter((e) => (e as HTMLElement).offsetParent)
        .map((e) => e.getBoundingClientRect())
        .filter((r) => r.width < 38 || r.height < 38)
        .map((r) => `${Math.round(r.width)}x${Math.round(r.height)}`),
    );
    if (fora.length) problemas.push(`${nome}: foto espremida ${fora.join(",")}`);
  };

  const loja = (await get("/lojas"))[0].id;
  const tabela = (await get("/tabelas-preco")).find((t: { padrao: boolean }) => t.padrao).id;
  const unidade = (await get("/unidades")).find((u: { sigla: string }) => u.sigla === "UN").id;
  const produto = (nome: string, valor: string) => post("/produtos", { nome, unidade_id: unidade, custo: "5,00", precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: loja, atual: "20000" }] });
  const a = await produto(LONGO, "1234567.89");
  const b = await produto(COLADO, "27.90");
  await request.post(`${base}/v1/produtos/${a.id}/fotos`, { headers: cabecalho, multipart: { arquivo: { name: "a.png", mimeType: "image/png", buffer: PNG } } });
  const clienteId = (await post("/clientes", { tipo_pessoa: "PF", nome: "Mercado da Praça", documento: "52998224725" })).id;
  const itens = [{ item_id: a.id, quantidade: "1", desconto: "5", desconto_tipo: "percentual" }, { item_id: b.id, quantidade: "9999" }];
  const venda = await post("/vendas", { cliente_id: clienteId, data: "2026-12-20", itens });
  const orc = await post("/orcamentos", { cliente_id: clienteId, data: "2026-12-20", itens });
  await post(`/orcamentos/${orc.id}/revisoes`, { motivo: "Antes de renegociar" });
  const atual = await get(`/orcamentos/${orc.id}`);
  await put(`/orcamentos/${orc.id}`, { cliente_id: clienteId, data: "2026-12-20", versao: atual.atualizado_em, itens: [{ item_id: a.id, quantidade: "3" }, { item_id: b.id, quantidade: "12000" }] }).catch((e: unknown) => problemas.push(`preparo orçamento: ${String(e).slice(0, 300)}`));
  const fornecedor = (await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Móveis Sul", razao_social: "Móveis Sul Ltda", documento: "11444777000161" })).id;
  const situacao = (await get("/situacoes-compra"))[0].id;
  const compra = await post("/compras-produtos", { fornecedor_id: fornecedor, data_emissao: "2026-12-20", situacao_id: situacao, itens: [{ item_id: a.id, quantidade: "1", custo_unit: "1234567,89" }, { item_id: b.id, quantidade: "9999", custo_unit: "1,50" }] });
  const ajuste = await post("/ajustes-estoque", { tipo: "saida", itens: [{ item_id: a.id, quantidade: "2" }, { item_id: b.id, quantidade: "9999" }] });
  const devol = await post("/devolucoes", { pedido_id: venda.id, tipo: "devolucao", destino: "vale", itens: [{ ordem: 1, quantidade: "1" }] }).catch((e: unknown) => {
    problemas.push(`preparo devolução: ${String(e).slice(0, 300)}`);
    return null;
  });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await passo("venda-itens", async () => {
    await page.goto(`/vendas/${venda.id}`);
    await page.getByRole("tab", { name: "Itens" }).click();
    await foto("venda-itens", "ul.lp-lista .lp");
  });
  await passo("venda-editar", async () => {
    await page.goto(`/vendas/${venda.id}/editar`);
    await expect(page.getByText(COLADO).first()).toBeVisible({ timeout: 30_000 });
    await page.getByText(COLADO).first().scrollIntoViewIfNeeded();
    await foto("venda-editar");
  });
  await passo("venda-previa", async () => {
    await page.goto("/vendas");
    await page.getByRole("button", { name: `Prévia rápida do nº ${venda.numero}` }).first().click({ timeout: 15_000 });
    await expect(page.getByTestId("previa-rapida").locator(".lp").first()).toBeVisible();
    await foto("venda-previa");
  });
  await passo("orcamento-revisoes", async () => {
    await page.goto(`/orcamentos/${orc.id}`);
    await page.getByRole("tab", { name: "Revisões" }).click();
    await expect(page.getByTestId("comparacao")).toBeVisible({ timeout: 30_000 });
    await foto("orcamento-revisoes", ".rev-linha");
  });
  await passo("devolucao-detalhe", async () => {
    if (!devol) throw new Error("sem devolução");
    await page.goto("/vendas/devolucoes");
    await page.getByText(new RegExp(`^(nº )?${devol.numero}$`)).first().click({ timeout: 15_000 });
    await expect(page.locator("ul.lp-lista").first()).toBeVisible();
    await foto("devolucao-detalhe", "ul.lp-lista .lp");
  });
  await passo("devolucao-nova", async () => {
    await page.goto(`/vendas/devolucoes/nova?venda=${venda.numero}`);
    await expect(page.getByText(COLADO).first()).toBeVisible({ timeout: 30_000 });
    await page.getByText(COLADO).first().scrollIntoViewIfNeeded();
    await foto("devolucao-nova");
  });
  await passo("ajuste-gaveta", async () => {
    await page.goto("/estoque/ajustes");
    await page.getByText(new RegExp(`^(nº )?${ajuste.numero}$`)).first().click({ timeout: 15_000 });
    await expect(page.locator("ul.lp-lista").first()).toBeVisible();
    await foto("ajuste-gaveta", "ul.lp-lista .lp");
  });
  await passo("ajuste-novo", async () => {
    await page.goto(`/estoque/ajustes/novo?item=${b.id}&qtd=2&tipo=saida`);
    await expect(page.getByText(COLADO).first()).toBeVisible({ timeout: 30_000 });
    await page.getByText(COLADO).first().scrollIntoViewIfNeeded();
    await foto("ajuste-novo");
  });
  await passo("compra-gaveta-receber", async () => {
    await page.goto(`/estoque/compras-produtos?compra=${compra.id}`);
    await expect(page.locator("ul.lp-lista .lp").first()).toBeVisible({ timeout: 30_000 });
    await foto("compra-gaveta", "ul.lp-lista .lp");
    await page.getByRole("button", { name: "Receber mercadoria" }).click();
    await expect(page.getByRole("dialog", { name: /Receb/ }).first()).toBeVisible();
    await foto("receber-mercadoria");
  });
  await passo("compra-editar", async () => {
    await page.goto(`/estoque/compras-produtos/${compra.id}/editar`);
    await expect(page.getByText(COLADO).first()).toBeVisible({ timeout: 30_000 });
    await page.getByText(COLADO).first().scrollIntoViewIfNeeded();
    await foto("compra-editar");
  });
  await passo("movimentacoes", async () => {
    await page.goto("/estoque/movimentacoes");
    await expect(page.getByText(COLADO).first()).toBeVisible({ timeout: 30_000 });
    await foto("movimentacoes");
  });
  await passo("produtos-lista", async () => {
    await page.goto("/itens/produtos");
    await expect(page.getByText(COLADO).first()).toBeVisible({ timeout: 30_000 });
    await foto("produtos-lista");
  });

  await info.attach("problemas", { body: Buffer.from(problemas.join("\n") || "nenhum"), contentType: "text/plain" });
  console.log(`SONDA ${info.project.name}\n${problemas.join("\n")}`);
  expect(false, "reprovação proposital: sobe o relatório com as capturas").toBe(true);
});
