// FIN-IDEM: repetir operação financeira depois de a resposta do servidor se perder nunca grava duas vezes.
// Cobre as 5 operações no computador, tablet e celular (6 perfis): adiantamento de cliente, compra no cartão da empresa,
// estorno no cartão da empresa, cadastro de conta fixa e «Gerar agora» de conta fixa, mais troca de valor = nova intenção
// e fechamento intencional da janela descartando a chave. Confere tudo pelo que ficou gravado na API (sem postDataJSON()).
import { expect, test, type Locator } from "@playwright/test";
import { MEIO_DIA_FISCAL } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { avisoDeErro, avisoDeSucesso } from "./helpers/aviso";
import { caixaBusca, campoBusca } from "./helpers/campos";
import { entrar } from "./helpers/empresa";
import { perderPrimeiraResposta } from "./helpers/falhar-rota";
import { contaBancaria } from "./helpers/financeiro-api";
import { escolherDaLista } from "./helpers/listas";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

async function clicarProtegido(bt: Locator) {
  await expect(bt).toBeVisible();
  await expect(bt).not.toHaveAttribute("aria-disabled", "true");
  await bt.click();
}

test("FIN-IDEM: as cinco operações financeiras não duplicam quando a resposta se perde e a pessoa repete", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const { celular, toque } = perfil(info);
  const sufixo = info.project.name.replace(/[^a-z0-9]/gi, "");
  const api = await empresaPorApi(request, { prefixo: "finidem", empresa: `Fin Idem ${sufixo}`, nome: "Dono Fin Idem", base }, info);
  const { email, get, post } = api;

  const conta = await contaBancaria(api);
  const nomeCliente = `Cliente Idem ${sufixo}`;
  const clienteId = (await post("/clientes", { tipo_pessoa: "PF", nome: nomeCliente })).id as string;
  const cartaoId = (await post("/financeiro/cartoes", { nome: `Visa Idem ${sufixo}`, dia_fechamento: 10, dia_vencimento: 20, limite: "5.000,00" })).id as string;
  const saldoConta = async () => Number((await get(`/financeiro/contas-bancarias/${conta}`)).saldo);
  const saldoInicial = await saldoConta();

  await entrar(page, email, { exato: true, aguardarSaida: true });

  // ---- 1) Adiantamento de cliente ----
  await test.step("adiantamento de cliente repete com a mesma chave e grava uma vez só", async () => {
    const chaves = await perderPrimeiraResposta(page, "/v1/financeiro/creditos-cliente");
    await page.goto("/financeiro/credito-cliente");
    await page.getByTestId("novo-adiantamento").click();
    const dialogo = page.getByRole("dialog", { name: "Registrar adiantamento" });
    await campoBusca(page, toque, "Buscar cliente", dialogo).click();
    await caixaBusca(page, toque, "Buscar cliente", dialogo).fill(nomeCliente);
    await page.getByRole("option", { name: new RegExp(nomeCliente) }).click();
    await page.getByTestId("adiantamento-valor").fill("150,00");

    await page.getByTestId("confirmar-adiantamento").click();
    await expect.poll(() => chaves.length).toBe(1);
    await expect(dialogo.locator(".note.warn")).toBeVisible();
    await expect(page.getByTestId("confirmar-adiantamento")).toBeEnabled();

    await page.getByTestId("confirmar-adiantamento").click();
    await expect(avisoDeSucesso(page, /Adiantamento de .* registrado/)).toBeVisible();
    await expect(page.getByTestId("extrato-saldo")).toContainText("150,00");

    expect(chaves).toHaveLength(2);
    expect(chaves[0]).not.toBe("");
    expect(chaves[1]).toBe(chaves[0]);
    const creditos = (await get(`/financeiro/creditos-cliente?cliente_id=${clienteId}`)) as { items: { valor: string }[]; saldo_total: string };
    expect(creditos.items).toHaveLength(1);
    expect(Number(creditos.saldo_total)).toBeCloseTo(150, 2);
    expect(await saldoConta()).toBeCloseTo(saldoInicial + 150, 2);
    await page.unrouteAll();
  });

  // ---- 2) Compra no cartão da empresa ----
  let compraItemId = "";
  await test.step("compra no cartão da empresa repete com a mesma chave e grava uma vez só", async () => {
    const chaves = await perderPrimeiraResposta(page, `/v1/financeiro/cartoes/${cartaoId}/itens`);
    await page.goto("/financeiro/cartoes");
    await page.getByTestId("lancar-compra").first().click();
    await page.getByTestId("compra-descricao").fill("Compra Idem E2E");
    await page.getByTestId("compra-valor").fill("200,00");
    await escolherDaLista(page.getByTestId("compra-plano"), { index: 1 });

    await page.getByTestId("salvar-compra").click();
    await expect.poll(() => chaves.length).toBe(1);
    await expect(page.getByRole("dialog").last().locator(".note.warn")).toBeVisible();
    await expect(page.getByTestId("salvar-compra")).toBeEnabled();

    await page.getByTestId("salvar-compra").click();
    await expect(avisoDeSucesso(page, "Compra lançada na fatura")).toBeVisible();

    expect(chaves).toHaveLength(2);
    expect(chaves[0]).not.toBe("");
    expect(chaves[1]).toBe(chaves[0]);
    const faturas = ((await get(`/financeiro/cartoes/faturas?cartao_id=${cartaoId}`)) as { items: { id: string }[] }).items;
    const itens = (await Promise.all(faturas.map((f) => get(`/financeiro/cartoes/faturas/${f.id}`)))).flatMap(
      (f) => f.itens as { id: string; natureza: string; descricao: string; valor: string }[],
    );
    const compras = itens.filter((i) => i.natureza === "compra");
    expect(compras).toHaveLength(1);
    expect(Number(compras[0]!.valor)).toBeCloseTo(200, 2);
    compraItemId = compras[0]!.id;
    await page.unrouteAll();
  });

  // ---- 3) Estorno no cartão da empresa ----
  await test.step("estorno no cartão da empresa repete com a mesma chave e grava uma vez só", async () => {
    const chaves = await perderPrimeiraResposta(page, `/v1/financeiro/cartoes/itens/${compraItemId}/estorno`);
    const linhaFatura = page.getByTestId("linha-fatura").first();
    await (celular ? linhaFatura : linhaFatura.getByTestId("abrir-fatura")).click();
    await page.getByTestId("estornar-item").first().click();
    await page.getByTestId("estorno-valor").fill("60,00");

    await page.getByTestId("confirmar-estorno").click();
    await expect.poll(() => chaves.length).toBe(1);
    await expect(page.getByRole("dialog").last().locator(".note.warn")).toBeVisible();
    await expect(page.getByTestId("confirmar-estorno")).toBeEnabled();

    await page.getByTestId("confirmar-estorno").click();
    await expect(avisoDeSucesso(page, "Estorno lançado")).toBeVisible();

    expect(chaves).toHaveLength(2);
    expect(chaves[0]).not.toBe("");
    expect(chaves[1]).toBe(chaves[0]);
    const faturas = ((await get(`/financeiro/cartoes/faturas?cartao_id=${cartaoId}`)) as { items: { id: string }[] }).items;
    const itens = (await Promise.all(faturas.map((f) => get(`/financeiro/cartoes/faturas/${f.id}`)))).flatMap(
      (f) => f.itens as { natureza: string; valor: string }[],
    );
    const estornos = itens.filter((i) => i.natureza === "estorno");
    expect(estornos).toHaveLength(1);
    expect(Number(estornos[0]!.valor)).toBeCloseTo(60, 2);
    await page.unrouteAll();
  });

  // ---- 4) Cadastro de conta fixa ----
  let fixaId = "";
  const nomeFixa = `Internet Idem ${sufixo}`;
  await test.step("cadastro de conta fixa repete com a mesma chave e grava uma conta fixa e uma fatura", async () => {
    const chaves = await perderPrimeiraResposta(page, "/v1/financeiro/contas-fixas");
    await page.goto("/financeiro/contas-fixas");
    await page.getByTestId("nova-fixa").click();
    await page.getByTestId("fixa-descricao").fill(nomeFixa);
    await page.getByTestId("fixa-valor").fill("120,00");
    await escolherDaLista(page.getByTestId("fixa-plano"), { index: 1 });

    await page.getByTestId("salvar-fixa").click();
    await expect.poll(() => chaves.length).toBe(1);
    await expect(page.getByRole("dialog").last().locator(".note.warn")).toBeVisible();
    await expect(page.getByTestId("salvar-fixa")).toBeEnabled();

    await page.getByTestId("salvar-fixa").click();
    await expect(avisoDeSucesso(page, "Conta fixa salva")).toBeVisible();

    expect(chaves).toHaveLength(2);
    expect(chaves[0]).not.toBe("");
    expect(chaves[1]).toBe(chaves[0]);
    const fixas = ((await get("/financeiro/contas-fixas")) as { items: { id: string; descricao: string; gerados: number }[] }).items;
    expect(fixas).toHaveLength(1);
    expect(fixas[0]!.descricao).toBe(nomeFixa);
    expect(fixas[0]!.gerados).toBe(1);
    fixaId = fixas[0]!.id;
    const pagar = (await get("/financeiro/contas-a-pagar?origem=conta_fixa&de=2000-01-01&ate=2099-12-31")) as { items: unknown[] };
    expect(pagar.items).toHaveLength(1);
    await page.unrouteAll();
  });

  // ---- 5) «Gerar agora» de conta fixa ----
  await test.step("«Gerar agora» de conta fixa repete com a mesma chave e gera apenas uma nova fatura", async () => {
    const chaves = await perderPrimeiraResposta(page, `/v1/financeiro/contas-fixas/${fixaId}/gerar-agora`);
    const acionarGerarAgora = async (abrirDetalhe: boolean) => {
      if (celular) {
        if (abrirDetalhe) await page.getByTestId("linha-fixa").first().click();
        await page.getByTestId("fixa-gerar-agora").click();
        await clicarProtegido(page.getByRole("dialog").last().getByRole("button", { name: "Gerar fatura", exact: true }));
      } else {
        await page.getByRole("button", { name: `Mais ações de ${nomeFixa}` }).click();
        await page.getByRole("button", { name: "Gerar a próxima fatura agora" }).click();
      }
    };

    await acionarGerarAgora(true);
    await expect.poll(() => chaves.length).toBe(1);
    await expect(avisoDeErro(page)).toBeVisible();
    if (celular) await expect(page.getByTestId("fixa-gerar-agora")).toBeEnabled();

    await acionarGerarAgora(false);
    await expect(avisoDeSucesso(page, "Fatura gerada em Contas a pagar")).toBeVisible();

    expect(chaves).toHaveLength(2);
    expect(chaves[0]).not.toBe("");
    expect(chaves[1]).toBe(chaves[0]);
    const fixa = (await get(`/financeiro/contas-fixas/${fixaId}`)) as { gerados: number };
    expect(fixa.gerados).toBe(2);
    const pagar = (await get("/financeiro/contas-a-pagar?origem=conta_fixa&de=2000-01-01&ate=2099-12-31")) as { items: unknown[] };
    expect(pagar.items).toHaveLength(2);
    await page.unrouteAll();
  });
});

test("FIN-IDEM: mudar o valor cria nova intenção e fechar a janela de propósito descarta a chave", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const { celular, toque } = perfil(info);
  const sufixo = info.project.name.replace(/[^a-z0-9]/gi, "");
  const api = await empresaPorApi(request, { prefixo: "finidemch", empresa: `Fin Idem Chave ${sufixo}`, nome: "Dono Fin Idem Chave", base }, info);
  const { email, get, post } = api;

  const nomeCliente = `Cliente Chave ${sufixo}`;
  const clienteId = (await post("/clientes", { tipo_pessoa: "PF", nome: nomeCliente })).id as string;
  await entrar(page, email, { exato: true, aguardarSaida: true });
  await page.goto("/financeiro/credito-cliente");

  // 1) Mudar o valor após resposta perdida troca a chave e grava o novo valor como nova intenção
  await test.step("mudar o valor gera nova chave de idempotência", async () => {
    const chaves = await perderPrimeiraResposta(page, "/v1/financeiro/creditos-cliente");
    await page.getByTestId("novo-adiantamento").click();
    const dialogo = page.getByRole("dialog", { name: "Registrar adiantamento" });
    await campoBusca(page, toque, "Buscar cliente", dialogo).click();
    await caixaBusca(page, toque, "Buscar cliente", dialogo).fill(nomeCliente);
    await page.getByRole("option", { name: new RegExp(nomeCliente) }).click();
    await page.getByTestId("adiantamento-valor").fill("80,00");

    await page.getByTestId("confirmar-adiantamento").click();
    await expect.poll(() => chaves.length).toBe(1);
    await expect(dialogo.locator(".note.warn")).toBeVisible();
    await expect(page.getByTestId("confirmar-adiantamento")).toBeEnabled();

    await page.getByTestId("adiantamento-valor").fill("90,00");
    await page.getByTestId("confirmar-adiantamento").click();
    await expect(avisoDeSucesso(page, /Adiantamento de .* registrado/)).toBeVisible();

    expect(chaves).toHaveLength(2);
    expect(chaves[0]).not.toBe("");
    expect(chaves[1]).not.toBe("");
    expect(chaves[1]).not.toBe(chaves[0]);
    const creditos = (await get(`/financeiro/creditos-cliente?cliente_id=${clienteId}`)) as { items: { valor: string }[]; saldo_total: string };
    expect(creditos.items).toHaveLength(2);
    expect(Number(creditos.saldo_total)).toBeCloseTo(170, 2);
    await page.unrouteAll();
  });

  // 2) Fechar a janela de propósito descarta a chave: reabrir e digitar o mesmo valor cria uma nova intenção
  await test.step("fechar a janela de propósito descarta a chave anterior", async () => {
    const chaves = await perderPrimeiraResposta(page, "/v1/financeiro/creditos-cliente");
    const dialogo = page.getByRole("dialog", { name: "Registrar adiantamento" });
    await page.getByTestId("novo-adiantamento").click();
    await page.getByTestId("adiantamento-valor").fill("40,00");

    await page.getByTestId("confirmar-adiantamento").click();
    await expect.poll(() => chaves.length).toBe(1);
    await expect(dialogo.locator(".note.warn")).toBeVisible();
    await expect(page.getByTestId("confirmar-adiantamento")).toBeEnabled();

    await dialogo.getByRole("button", { name: "Cancelar", exact: true }).click();
    if (celular) {
      await clicarProtegido(page.getByRole("dialog", { name: "Sair sem salvar?" }).getByRole("button", { name: "Sair sem salvar" }));
    }
    await expect(page.getByTestId("adiantamento-valor")).toHaveCount(0);

    await page.getByTestId("novo-adiantamento").click();
    await page.getByTestId("adiantamento-valor").fill("40,00");
    await page.getByTestId("confirmar-adiantamento").click();
    await expect(avisoDeSucesso(page, /Adiantamento de .* registrado/)).toBeVisible();

    expect(chaves).toHaveLength(2);
    expect(chaves[0]).not.toBe("");
    expect(chaves[1]).not.toBe("");
    expect(chaves[1]).not.toBe(chaves[0]);
    const creditos = (await get(`/financeiro/creditos-cliente?cliente_id=${clienteId}`)) as { items: { valor: string }[]; saldo_total: string };
    expect(creditos.items).toHaveLength(4);
    expect(Number(creditos.saldo_total)).toBeCloseTo(250, 2);
    await page.unrouteAll();
  });
});
