// CEL-13A: contas a pagar e a receber no celular — lista agrupada por vencimento, filtros em folha, totais fiéis ao
// filtro/loja/permissão, baixa parcial com saldo restante, trava de duplo toque entre vistas (rotação para 844 px) e
// Idempotency-Key (nunca baixa duas vezes), baixa em lote com confirmação protegida, lançamento recorrente e leitor de
// boleto, aprovação pela alçada (`AprovacaoCaixa`), confirmação antes de enviar Pix/link, estados de erro/sem rede,
// claro/escuro, 360 px com texto a 200 % sem rolagem lateral e preservação na rotação.
// No computador e no tablet as telas existentes seguem intactas.
import { expect, test, type Page } from "@playwright/test";
import { DIA_FISCAL, MEIO_DIA_FISCAL, somarDias } from "./datas";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { esperarFechamentoDasFolhas } from "./helpers/esperas";
import { falharEmOrdem, respostaProblema } from "./helpers/falhar-rota";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { clicarBaixarFin, confirmarEnvioCelular, ehCelularFin } from "./helpers/financeiro-celular";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";
import { escolherDaLista } from "./helpers/listas";
import { emailsPara } from "./helpers/mailpit";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const COMP = DIA_FISCAL.slice(0, 7) + "-01";
const VENCIDA = somarDias(DIA_FISCAL, -3);
const FUTURA = somarDias(DIA_FISCAL, 5);
const LAYOUT = { minimo: 44, navegacao: ".fin-cel .cel-topo button, .fin-cel .cel-rodape button, .cel-barra button, .cel-barra a" };

/** Confere a tela atual a 360 px com o texto de todos os elementos dobrado (200 %), depois devolve medidas e viewport. */
async function conferir360Texto200(page: Page, nome: string) {
  const antes = page.viewportSize()!;
  if (antes.width !== 360) await page.setViewportSize({ width: 360, height: antes.height });
  await page.evaluate(() => {
    const els = [...document.querySelectorAll<HTMLElement>("body *")];
    const medidas = els.map((el) => [el, parseFloat(getComputedStyle(el).fontSize), el.style.fontSize] as const);
    document.documentElement.style.fontSize = "200%";
    for (const [el, px, orig] of medidas) {
      el.dataset.origFs = orig;
      el.style.fontSize = `${px * 2}px`;
    }
  });
  try {
    await semRolagemLateral(page, { referencia: "dispositivo", tolerancia: 1, mensagem: `${nome} a 360 px com texto em 200%` });
  } finally {
    await page.evaluate(() => {
      document.documentElement.style.fontSize = "";
      for (const el of document.querySelectorAll<HTMLElement>("[data-orig-fs]")) {
        el.style.fontSize = el.dataset.origFs ?? "";
        delete el.dataset.origFs;
      }
    });
    if (antes.width !== 360) await page.setViewportSize(antes);
  }
}

test("CEL-13A: lista, filtros, baixa parcial sem duplicar na rotação, lote, recorrente, Pix protegido e piores casos", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const api = await empresaPorApi(request, { prefixo: "cel13a", empresa: "Financeiro Celular E2E", nome: "Dora Fin", base }, info);
  const conta = await contaBancaria(api);
  const forma = await formaDePagamento(api, "boleto");
  const despesa = await planoDeContas(api, "despesa");
  const receita = await planoDeContas(api, "receita");
  await api.put(`/financeiro/contas-bancarias/${conta}`, { nome: "Conta Principal", pix_tipo: "cnpj", pix_chave: "42407426000104" });
  const emailPix = emailUnico("pix.cel13a", info);
  const cli = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Pix Celular", email: emailPix })).id as string;

  const pagarVencida = await api.post("/financeiro/contas-a-pagar", {
    descricao: "Energia elétrica atrasada",
    competencia: COMP,
    vencimento: VENCIDA,
    valor: "1.000,00",
    plano_conta_id: despesa,
    forma_pagamento_id: forma,
    conta_bancaria_id: conta,
  });
  await api.post("/financeiro/contas-a-pagar", {
    descricao: "Internet da loja",
    competencia: COMP,
    vencimento: DIA_FISCAL,
    valor: "200,00",
    plano_conta_id: despesa,
    forma_pagamento_id: forma,
    conta_bancaria_id: conta,
  });
  await api.post("/financeiro/contas-a-pagar", {
    descricao: "FornecedorNomeMuitoLongoSemEspacosParaEstressarALinhaNoCelular",
    competencia: COMP,
    vencimento: FUTURA,
    valor: "1.234.567,89",
    plano_conta_id: despesa,
    forma_pagamento_id: forma,
    conta_bancaria_id: conta,
  });
  const receber = await api.post("/financeiro/contas-a-receber", {
    descricao: "Recebimento com Pix",
    competencia: COMP,
    vencimento: DIA_FISCAL,
    valor: "350,00",
    pessoa_id: cli,
    plano_conta_id: receita,
    forma_pagamento_id: forma,
    conta_bancaria_id: conta,
  });

  await entrar(page, api.email, { exato: true, aguardarSaida: true });

  // Computador e tablet preservam as telas existentes
  if (!ehCelularFin(info)) {
    await page.goto("/financeiro/contas-a-pagar");
    await expect(page.getByTestId("lista-celular")).toHaveCount(0);
    await expect(page.getByText("Energia elétrica atrasada").first()).toBeVisible();
    await page.goto(`/financeiro/contas-a-pagar/${pagarVencida.id}`);
    await expect(page.getByTestId("lancamento-celular")).toHaveCount(0);
    await page.goto("/financeiro/contas-a-pagar/novo");
    await expect(page.getByTestId("lancamento-form-celular")).toHaveCount(0);
    // «Busca avançada»: recolher o painel sem aplicar não descarta o que foi digitado
    await page.goto("/financeiro/contas-a-pagar");
    const buscaAvancada = page.getByRole("button", { name: "Busca avançada", exact: true });
    await buscaAvancada.click();
    await page.getByLabel("Descrição", { exact: true }).fill("digitado e não aplicado");
    await buscaAvancada.click();
    await expect(page.getByLabel("Descrição", { exact: true })).toHaveCount(0);
    await buscaAvancada.click();
    await expect(page.getByLabel("Descrição", { exact: true })).toHaveValue("digitado e não aplicado");
    return;
  }

  // ---- 1) Lista agrupada por vencimento (vencidas primeiro), pílulas, totais, claro/escuro e 360 px a 200% ----
  await page.goto("/financeiro/contas-a-pagar");
  const lista = page.getByTestId("lista-celular");
  await expect(lista).toBeVisible();
  const linhas = page.getByTestId("linha-lancamento");
  await expect(linhas).toHaveCount(3);
  await expect(linhas.first()).toContainText("Energia elétrica atrasada"); // vencida primeiro
  await expect(lista).toContainText("1.235.767,89"); // total do período = 1.000 + 200 + 1.234.567,89

  for (const tema of TEMAS) {
    await aplicarTema(page, tema);
    await verificaLayout(page, LAYOUT);
  }
  await aplicarTema(page, "light");

  // 360 px com texto a 200%: lista sem rolagem lateral
  await conferir360Texto200(page, "lista de contas a pagar");

  // ---- 2) Folha de filtros: contagem viva, validação no servidor e total acompanha o filtro ----
  await page.getByRole("button", { name: /^Filtros/ }).click();
  await page.getByRole("button", { name: "Personalizado", exact: true }).click();
  await page.getByLabel("De", { exact: true }).fill(VENCIDA);
  await page.getByLabel("Até", { exact: true }).fill("");
  await page.getByRole("button", { name: /^Exibir / }).click();
  await expect(page.getByText("Informe a data inicial e a data final")).toBeVisible();
  await page.getByLabel("Até", { exact: true }).fill(VENCIDA);
  await expect(page.getByRole("button", { name: "Exibir 1 conta", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Exibir 1 conta", exact: true }).click();
  await expect(linhas).toHaveCount(1);
  await expect(lista).toContainText("1.000,00");

  // ---- 3) Conta + 360 px a 200% + baixa parcial com trava entre vistas (rotação para 844 px) e Idempotency-Key ----
  await linhas.first().click();
  await expect(page.getByTestId("lancamento-celular")).toBeVisible();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("Energia elétrica atrasada");
  await conferir360Texto200(page, "página da conta");

  let requisicoesBaixa = 0;
  const chaves: string[] = [];
  let liberarBaixa = () => {};
  const travarBaixa = new Promise<void>((r) => {
    liberarBaixa = r;
  });
  await page.route(`**/v1/financeiro/contas-a-pagar/${pagarVencida.id}/baixas`, async (rota) => {
    if (rota.request().method() !== "POST") return rota.fallback();
    requisicoesBaixa++;
    const chave = rota.request().headers()["idempotency-key"];
    if (chave) chaves.push(chave);
    await travarBaixa;
    return rota.continue();
  });

  const origViewport = page.viewportSize()!;
  try {
    await clicarBaixarFin(page);
    await expect(page.getByTestId("baixa-folha")).toBeVisible();
    await page.getByTestId("baixa-valor").fill("400,00");
    await expect(page.getByText(/Baixa parcial: restam R\$\s600,00 em aberto/)).toBeVisible();
    // folha preenchida pergunta antes de fechar; «Continuar editando» mantém o valor digitado
    await page.keyboard.press("Escape");
    await expect(page.getByRole("button", { name: "Continuar editando", exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Continuar editando", exact: true }).click();
    await expect(page.getByTestId("baixa-valor")).toHaveValue("400,00");
    const confirmarBaixa = page.getByTestId("confirmar-baixa");
    await expect(confirmarBaixa).toContainText("Confirmar pagamento parcial");
    await expect(confirmarBaixa).toBeEnabled();
    // envia e prende o POST: gira para 844 px (vista de mesa), valor permanece, botão continua travado e envia exatamente 1 POST
    await confirmarBaixa.click();
    await expect.poll(() => requisicoesBaixa).toBe(1);
    await expect(confirmarBaixa).toBeDisabled();
    await page.setViewportSize({ width: 844, height: origViewport.width });
    await expect(page.getByTestId("baixa-valor")).toHaveValue("400,00");
    const confirmarMesa = page.getByTestId("confirmar-baixa");
    await expect(confirmarMesa).toBeDisabled();
    await confirmarMesa.evaluate((el) => (el as HTMLElement).click());
    expect(requisicoesBaixa).toBe(1);
    liberarBaixa();
    await expect(page.getByText(/Baixa parcial registrada/)).toBeVisible();
    expect(requisicoesBaixa).toBe(1);
    expect(chaves).toHaveLength(1);
  } finally {
    liberarBaixa();
    await page.unroute(`**/v1/financeiro/contas-a-pagar/${pagarVencida.id}/baixas`);
    await page.setViewportSize(origViewport);
  }

  // saldo restante aparece na página da conta e na lista
  await expect(page.getByTestId("lancamento-celular")).toBeVisible();
  await expect(page.getByText(/Restam R\$\s600,00 em aberto/)).toBeVisible();
  const detParcial = await api.get(`/financeiro/contas-a-pagar/${pagarVencida.id}`);
  expect(detParcial.baixas).toHaveLength(1);
  expect(detParcial.saldo).toBe("600.00");

  // quitar o restante: botão principal vira «Reabrir» e secundário vira «Recibo»
  await clicarBaixarFin(page);
  await expect(page.getByTestId("baixa-valor")).toHaveValue("600,00");
  await expect(page.getByTestId("confirmar-baixa")).toBeEnabled();
  await page.getByTestId("confirmar-baixa").click();
  await expect(page.getByText(/Lançamento nº \d+ quitado/)).toBeVisible();
  await expect(page.getByTestId("reabrir-conta")).toBeVisible();
  await expect(page.getByRole("button", { name: "Recibo", exact: true })).toBeVisible();

  // ---- 4) Seleção em lote + pagamento em lote protegido ----
  await page.goto("/financeiro/contas-a-pagar");
  await page.getByRole("button", { name: "Mais ações", exact: true }).click();
  await page.getByRole("button", { name: "Selecionar", exact: true }).click();
  await page.getByTestId("linha-lancamento").filter({ hasText: "Internet da loja" }).getByRole("checkbox").check();
  const btLote = page.getByTestId("baixar-lote");
  await expect(btLote).toBeVisible();
  await expect(btLote).not.toHaveAttribute("aria-disabled", "true");
  await btLote.click();
  const confirmLote = page.getByRole("dialog").getByRole("button", { name: "Baixar", exact: true });
  await expect(confirmLote).toBeVisible();
  await expect(confirmLote).not.toHaveAttribute("aria-disabled", "true");
  await confirmLote.click();
  await expect(page.getByText(/1 baixado/)).toBeVisible();
  await expect(btLote).toHaveCount(0);

  // ---- 5) Nova conta: 360 px a 200%, recorrente mensal, leitor de boleto, erro em Mais opções e preservação na rotação ----
  await page.goto("/financeiro/contas-a-pagar/novo");
  await expect(page.getByTestId("lancamento-form-celular")).toBeVisible();
  await conferir360Texto200(page, "nova conta a pagar");

  // abrir e fechar a câmera do leitor de boleto
  await page.getByRole("button", { name: "Ler boleto", exact: true }).click();
  await expect(page.getByRole("dialog", { name: "Ler boleto" })).toBeVisible();
  await page.keyboard.press("Escape");

  // digitar, mudar para paisagem (>= 844 px) e voltar: nada se perde
  await page.getByTestId("lanc-descricao").fill("Aluguel mensal recorrente");
  await page.getByTestId("lanc-valor").fill("750,00");
  await escolherDaLista(page.getByTestId("lanc-plano"), { label: "1.1.1 - Aluguel" });
  const tamAntes = page.viewportSize()!;
  await page.setViewportSize({ width: 844, height: tamAntes.width });
  await expect(page.getByTestId("lanc-descricao")).toHaveValue("Aluguel mensal recorrente");
  await page.setViewportSize(tamAntes);
  await expect(page.getByTestId("lanc-descricao")).toHaveValue("Aluguel mensal recorrente");

  // erro do servidor num campo de «Mais opções» abre a seção sozinha e foca o campo
  await page.route("**/v1/financeiro/contas-a-pagar", (r) =>
    r.request().method() === "POST"
      ? r.fulfill(respostaProblema(422, "Unprocessable Entity", { detail: "validation failed", errors: [{ location: "body.observacao", message: "Observação inválida no teste." }] }))
      : r.fallback(),
  );
  const btSalvar = page.getByTestId("salvar-lancamento");
  await expect(btSalvar).not.toHaveAttribute("aria-disabled", "true");
  await btSalvar.click();
  await expect(page.getByText("Observação inválida no teste.")).toBeVisible();
  await page.unroute("**/v1/financeiro/contas-a-pagar");

  // ligar recorrente mensal e salvar: cria conta fixa mensal e gera a primeira
  await page.getByRole("switch", { name: "Lançamento mensal recorrente" }).click();
  await expect(btSalvar).toContainText("Salvar recorrente");
  await expect(btSalvar).not.toHaveAttribute("aria-disabled", "true");
  await btSalvar.click();
  await expect(page.getByText("Conta fixa mensal criada")).toBeVisible();
  const fixas = (await api.get("/financeiro/contas-fixas")) as { items: { descricao: string; unidade: string }[] };
  expect(fixas.items.some((x) => x.descricao === "Aluguel mensal recorrente" && x.unidade === "mes")).toBe(true);

  // ---- 6) Envio de Pix no celular pergunta antes (só falso do espelho) ----
  await page.goto(`/financeiro/contas-a-receber/${receber.id}`);
  await page.getByRole("button", { name: "Cobrar", exact: true }).click();
  await page.getByRole("button", { name: "Gerar Pix e link de pagamento", exact: true }).click();
  await page.getByLabel("Enviar por e-mail").fill(emailPix);
  await page.getByTestId("pix-enviar").click();
  const pergPix = page.getByRole("dialog").filter({ hasText: "Enviar Pix por e-mail?" }).last();
  await expect(pergPix).toBeVisible();
  await pergPix.getByRole("button", { name: "Cancelar", exact: true }).click();
  expect((await emailsPara(page.request, emailPix)).length).toBe(0);
  await page.getByTestId("pix-enviar").click();
  const btEnvPix = page.getByRole("dialog").filter({ hasText: "Enviar Pix por e-mail?" }).last().getByRole("button", { name: "Enviar Pix", exact: true });
  await expect(btEnvPix).not.toHaveAttribute("aria-disabled", "true");
  await btEnvPix.click();
  await expect.poll(async () => (await emailsPara(page.request, emailPix)).length, { timeout: 15_000 }).toBe(1);

  // ---- 7) Erro 500 e sem rede na lista ----
  await page.route("**/v1/financeiro/contas-a-pagar*", (r) => r.fulfill(respostaProblema(500, "Falha simulada")));
  await page.goto("/financeiro/contas-a-pagar");
  await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar" })).toBeVisible();
  await page.unroute("**/v1/financeiro/contas-a-pagar*");
  await page.getByRole("button", { name: "Tentar novamente" }).first().click();
  await expect(page.getByTestId("linha-lancamento").first()).toBeVisible();

  await page.route("**/v1/financeiro/contas-a-pagar*", (r) => r.abort("internetdisconnected"));
  await page.goto("/financeiro/contas-a-pagar");
  await expect(page.getByText("Sem conexão com a internet")).toBeVisible({ timeout: 15_000 });
  await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar" })).toHaveCount(0);
  await page.unroute("**/v1/financeiro/contas-a-pagar*");
  await page.getByRole("button", { name: "Tentar novamente" }).first().click();
  await expect(page.getByText("Sem conexão com a internet")).toHaveCount(0);
  await expect(page.getByTestId("linha-lancamento").first()).toBeVisible();
});

test("CEL-13A: girar o celular não muda o que foi digitado, e cada abertura começa do registro", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  if (!ehCelularFin(info)) return;
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const api = await empresaPorApi(request, { prefixo: "cel13ag", empresa: "Giro Celular E2E", nome: "Dora Giro", base }, info);
  const conta = await contaBancaria(api);
  const forma = await formaDePagamento(api, "boleto");
  const despesa = await planoDeContas(api, "despesa");
  const receita = await planoDeContas(api, "receita");
  await api.put(`/financeiro/contas-bancarias/${conta}`, { nome: "Conta Principal", pix_tipo: "cnpj", pix_chave: "42407426000104" });
  const loja = (await api.get("/lojas"))[0].id as string;
  await api.put(`/financeiro/cobranca/lojas/${loja}`, { encargos_ativo: true, multa_pct: "2", juros_mes_pct: "1", carencia_dias: 0, regua_ativa: false });
  const cli = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Atrasado", email: emailUnico("giro.cel13a", info) })).id as string;
  const receber = (await api.post("/financeiro/contas-a-receber", {
    descricao: "Mensalidade atrasada",
    competencia: COMP,
    vencimento: somarDias(DIA_FISCAL, -10),
    valor: "1.000,00",
    pessoa_id: cli,
    plano_conta_id: receita,
    forma_pagamento_id: forma,
    conta_bancaria_id: conta,
  })).id as string;
  const parcial = (await api.post("/financeiro/contas-a-pagar", {
    descricao: "Fornecedor pago em parte",
    competencia: COMP,
    vencimento: DIA_FISCAL,
    valor: "1.000,00",
    plano_conta_id: despesa,
    forma_pagamento_id: forma,
    conta_bancaria_id: conta,
  })).id as string;
  await api.post(`/financeiro/contas-a-pagar/${parcial}/baixas`, { data: DIA_FISCAL, valor: "700,00" });
  const contaPix = (await api.post("/financeiro/contas-a-receber", {
    descricao: "Conta para o Pix",
    competencia: COMP,
    vencimento: DIA_FISCAL,
    valor: "80,00",
    pessoa_id: cli,
    plano_conta_id: receita,
    forma_pagamento_id: forma,
    conta_bancaria_id: conta,
  })).id as string;

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  const retrato = page.viewportSize()!;
  const deitado = { width: 844, height: retrato.width };

  // ---- multa, juros e desconto digitados na baixa sobrevivem ao giro, e é o digitado que se grava ----
  await page.goto(`/financeiro/contas-a-receber/${receber}`);
  await clicarBaixarFin(page);
  const multa = page.getByLabel("Multa", { exact: true });
  const juros = page.getByLabel("Juros", { exact: true });
  const desconto = page.getByTestId("baixa-desconto");
  await expect(multa).toHaveValue("20,00"); // sugestão da política da loja
  await multa.fill("7,00");

  // fechar descartando: a abertura seguinte volta à sugestão
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Sair sem salvar", exact: true }).click();
  await expect(page.getByTestId("baixa-folha")).toHaveCount(0);
  await esperarFechamentoDasFolhas(page);
  await clicarBaixarFin(page);
  await expect(multa).toHaveValue("20,00");

  await multa.fill("7,00");
  await juros.fill("0,00");
  await desconto.fill("5,00");
  for (const tamanho of [deitado, retrato]) {
    await page.setViewportSize(tamanho);
    await expect(page.getByTestId("baixa-encargos")).toBeVisible(); // a sugestão já está na tela nova
    await expect(multa).toHaveValue("7,00");
    await expect(juros).toHaveValue("0,00");
    await expect(desconto).toHaveValue("5,00");
  }
  await page.getByTestId("confirmar-baixa").click();
  await expect(page.getByText(/Lançamento nº \d+ quitado/)).toBeVisible();
  const recebida = await api.get(`/financeiro/contas-a-receber/${receber}`);
  expect(recebida.baixas).toHaveLength(1);
  expect(recebida.baixas[0]).toMatchObject({ multa: "7.00", juros: "0.00", desconto: "5.00" });

  // ---- valores e datas de parcela editados à mão sobrevivem ao giro ----
  await page.goto("/financeiro/contas-a-pagar/novo");
  await page.getByTestId("lanc-descricao").fill("Parcelas digitadas");
  await page.getByTestId("lanc-valor").fill("900,00");
  await escolherDaLista(page.getByTestId("lanc-plano"), { label: "1.1.1 - Aluguel" });
  await page.getByTestId("parcelado").click();
  await page.getByTestId("parcelas-qtd").fill("3");
  const segunda = somarDias(DIA_FISCAL, 41);
  const valorDa = (n: number) => page.getByLabel(`Valor da parcela ${n}`, { exact: true });
  const dataDa = (n: number) => page.getByLabel(`Vencimento da parcela ${n}`, { exact: true });
  await valorDa(1).fill("500,00");
  await valorDa(2).fill("250,00");
  await valorDa(3).fill("150,00");
  await dataDa(2).fill(segunda);
  for (const tamanho of [deitado, retrato]) {
    await page.setViewportSize(tamanho);
    await expect(valorDa(1)).toHaveValue("500,00");
    await expect(valorDa(2)).toHaveValue("250,00");
    await expect(valorDa(3)).toHaveValue("150,00");
    await expect(dataDa(2)).toHaveValue(segunda);
  }
  const salvar = page.getByTestId("salvar-lancamento");
  await expect(salvar).not.toHaveAttribute("aria-disabled", "true");
  await salvar.click();
  await expect(page.getByText("3 parcelas criadas")).toBeVisible();
  const criadas = (await api.get("/financeiro/contas-a-pagar?q=Parcelas%20digitadas&per_page=10")) as { items: { vencimento: string; valor: string }[] };
  expect(criadas.items.map((x) => [x.vencimento, x.valor])).toEqual([
    [DIA_FISCAL, "500.00"],
    [segunda, "250.00"],
    [somarDias(DIA_FISCAL, 60), "150.00"],
  ]);

  // ---- a folha de filtros parte do que vale na lista, não do rascunho da abertura anterior ----
  await page.goto("/financeiro/contas-a-pagar");
  const linhas = page.getByTestId("linha-lancamento");
  await expect(linhas.filter({ hasText: "Fornecedor pago em parte" })).toBeVisible();
  const botaoFiltros = page.getByRole("button", { name: /^Filtros/ });
  await botaoFiltros.click();
  await expect(page.getByRole("button", { name: /^Exibir / })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("button", { name: /^Exibir / })).toHaveCount(0);
  await esperarFechamentoDasFolhas(page);
  const pilulaPagas = page.getByTestId("lista-celular").getByRole("button", { name: /^Pagas/ });
  await pilulaPagas.click();
  await expect(linhas.filter({ hasText: "Fornecedor pago em parte" })).toHaveCount(0);
  await botaoFiltros.click();
  await page.getByRole("button", { name: /^Exibir / }).click();
  await expect(page.getByRole("button", { name: /^Exibir / })).toHaveCount(0);
  await esperarFechamentoDasFolhas(page);
  await expect(pilulaPagas).toHaveAttribute("aria-pressed", "true");
  await expect(linhas.filter({ hasText: "Fornecedor pago em parte" })).toHaveCount(0);
  await pilulaPagas.click(); // tira a situação

  // ---- a barra de seleção mostra o saldo que será pago, não o valor da conta ----
  await page.getByRole("button", { name: "Mais ações", exact: true }).click();
  await page.getByRole("button", { name: "Selecionar", exact: true }).click();
  await linhas.filter({ hasText: "Fornecedor pago em parte" }).getByRole("checkbox").check();
  const rodape = page.getByTestId("rodape-tarefa");
  await expect(rodape).toContainText("1 conta · saldo a pagar");
  await expect(rodape).toContainText(/R\$\s300,00/);
  await expect(rodape).not.toContainText("1.000,00");

  // ---- o erro do Pix não volta quando a janela é aberta de novo ----
  await page.route("**/v1/financeiro/pix-api", (r) => r.fulfill(respostaProblema(422, "Unprocessable Entity", { detail: "Falha simulada ao gerar o Pix." })));
  await page.goto(`/financeiro/contas-a-receber/${contaPix}`);
  const abrirPix = async () => {
    await page.getByRole("button", { name: "Cobrar", exact: true }).click();
    await page.getByRole("button", { name: "Gerar Pix e link de pagamento", exact: true }).click();
  };
  await abrirPix();
  await page.getByTestId("pix-dinamico-gerar").click();
  await confirmarEnvioCelular(page, info, "Gerar Pix");
  await expect(page.getByTestId("pix-dinamico-erro")).toBeVisible();
  await page.getByRole("button", { name: "Fechar", exact: true }).last().click();
  await expect(page.getByTestId("pix-dinamico")).toHaveCount(0);
  await esperarFechamentoDasFolhas(page);
  await abrirPix();
  await expect(page.getByTestId("pix-dinamico-gerar")).toBeVisible();
  await expect(page.getByTestId("pix-dinamico-erro")).toHaveCount(0);
});

test("CEL-13A: aprovação de pagamento alcançável no celular pela alçada", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.medio);
  if (!ehCelularFin(info)) return;
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const api = await empresaPorApi(request, { prefixo: "cel13ap", empresa: "Alçada Celular E2E", nome: "Dona Alcada", base }, info);
  const lojas = await api.get("/lojas");
  const conta = await contaBancaria(api);
  const forma = await formaDePagamento(api, "boleto");
  const despesa = await planoDeContas(api, "despesa");
  await api.put("/config/alcada", { tipo: "pagamento", limite: "500,00", ativo: true });
  const lanc = (await api.post("/financeiro/contas-a-pagar", {
    descricao: "Pagamento acima da alçada",
    competencia: COMP,
    vencimento: DIA_FISCAL,
    valor: "900,00",
    plano_conta_id: despesa,
    forma_pagamento_id: forma,
    conta_bancaria_id: conta,
  })).id as string;
  const grupo = (await api.post("/grupos-acesso", { nome: "Aprovadores Cel", permissoes: ["alcada.aprovar", "alcada.ver", "financeiro.pagar.ver"] })).id as string;
  const emailAp = emailUnico("aprov.cel13a", info);
  await api.post("/funcionarios", {
    nome: "Gerente Celular",
    email: emailAp,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto(`/financeiro/contas-a-pagar/${lanc}`);
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Precisa de aprovação");
  await page.getByTestId("solicitar-aprovacao").click();
  await expect(page.getByTestId("aprovacao-badge")).toContainText("Aguardando aprovação");

  const ctxAp = await contextoDoPerfil(browser, info);
  try {
    const ap = await ctxAp.newPage();
    await ap.clock.setFixedTime(MEIO_DIA_FISCAL);
    await entrar(ap, emailAp, { exato: true, aguardarSaida: true });
    await ap.goto(`/financeiro/contas-a-pagar/${lanc}`);
    const analisar = ap.getByTestId("analisar-aprovacao");
    await expect(analisar).not.toHaveAttribute("aria-disabled", "true");
    await analisar.click();
    await expect(ap.getByTestId("aprovar-celular")).toBeVisible();
    await verificaLayout(ap, LAYOUT);
    const btAprovar = ap.getByTestId("aprovar");
    await expect(btAprovar).not.toHaveAttribute("aria-disabled", "true");
    await btAprovar.click();
    await expect(ap.getByTestId("aprovacao-badge")).toContainText("Aprovada");
  } finally {
    await ctxAp.close();
  }
});

test("CEL-13A: o comprovante escolhido no celular segue com a baixa depois de girar, e a falha do envio não repete a baixa", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  if (!ehCelularFin(info)) return;
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const api = await empresaPorApi(request, { prefixo: "cel13ac", empresa: "Comprovante Celular E2E", nome: "Caio Comprovante", base }, info);
  const conta = await contaBancaria(api);
  const forma = await formaDePagamento(api, "boleto");
  const despesa = await planoDeContas(api, "despesa");
  const nova = async (descricao: string) =>
    (await api.post("/financeiro/contas-a-pagar", { descricao, competencia: COMP, vencimento: DIA_FISCAL, valor: "150,00", plano_conta_id: despesa, forma_pagamento_id: forma, conta_bancaria_id: conta })).id as string;
  const girada = await nova("Aluguel com comprovante");
  const falhou = await nova("Energia com comprovante");
  const anexos = async (id: string) => (await api.get(`/anexos?entidade=lancamento&entidade_id=${id}`)) as { nome: string }[];
  const baixas = async (id: string) => (await api.get(`/financeiro/contas-a-pagar/${id}`)).baixas as unknown[];
  const arquivo = { name: "comprovante.pdf", mimeType: "application/pdf", buffer: Buffer.from("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n") };

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  const retrato = page.viewportSize()!;
  const deitado = { width: 844, height: retrato.width };
  const folha = page.getByTestId("baixa-folha");
  const anexar = page.getByTestId("baixa-anexar");

  // ---- fechar descarta o arquivo: a abertura seguinte começa sem ele ----
  await page.goto(`/financeiro/contas-a-pagar/${girada}`);
  await clicarBaixarFin(page);
  await page.getByLabel("Comprovante da baixa").setInputFiles(arquivo);
  await expect(anexar).toContainText("comprovante.pdf");
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Sair sem salvar", exact: true }).click();
  await expect(folha).toHaveCount(0);
  await esperarFechamentoDasFolhas(page);
  await clicarBaixarFin(page);
  await expect(anexar).toContainText("Anexar comprovante");

  // ---- girar antes de confirmar: a vista deitada mostra o arquivo e o envia com a baixa ----
  await page.getByLabel("Comprovante da baixa").setInputFiles(arquivo);
  await page.setViewportSize(deitado);
  await expect(folha).toHaveCount(0); // a vista trocou de fato
  await expect(page.getByTestId("baixa-comprovante")).toContainText("comprovante.pdf");
  await page.getByTestId("confirmar-baixa").click();
  await expect(page.getByText(/Lançamento nº \d+ quitado/)).toBeVisible();
  await expect.poll(async () => (await anexos(girada)).map((a) => a.nome)).toEqual(["comprovante.pdf"]);
  expect(await baixas(girada)).toHaveLength(1);

  // ---- o envio do arquivo falha: a baixa fica registrada e só o anexo é reenviado ----
  await page.setViewportSize(retrato);
  await page.goto(`/financeiro/contas-a-pagar/${falhou}`);
  await clicarBaixarFin(page);
  await page.getByLabel("Comprovante da baixa").setInputFiles(arquivo);
  const envio = await falharEmOrdem(page, /\/v1\/anexos\?/, [500], "POST");
  await page.getByTestId("confirmar-baixa").click();
  const aviso = page.getByTestId("baixa-comprovante-falhou");
  await expect(aviso).toContainText("A baixa foi registrada, mas o comprovante «comprovante.pdf» não foi anexado");
  await expect(page.getByTestId("confirmar-baixa")).toHaveCount(0);
  expect(await baixas(falhou)).toHaveLength(1);
  expect(await anexos(falhou)).toHaveLength(0);
  await page.setViewportSize(deitado);
  await expect(aviso).toBeVisible();
  await page.setViewportSize(retrato);
  await expect(folha).toBeVisible();
  await page.getByTestId("baixa-reanexar").click();
  await expect(page.getByText("Comprovante anexado à conta.")).toBeVisible();
  await expect(folha).toHaveCount(0);
  expect(envio.chamadas()).toBe(2);
  expect(await baixas(falhou)).toHaveLength(1);
  expect(await anexos(falhou)).toHaveLength(1);
});

test("CEL-13A: a janela fechada com o comprovante em envio avisa a falha e não marca a abertura seguinte", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await page.clock.setFixedTime(MEIO_DIA_FISCAL);
  const api = await empresaPorApi(request, { prefixo: "cel13af", empresa: "Envio Fechado E2E", nome: "Flávia Envio", base }, info);
  const conta = await contaBancaria(api);
  const forma = await formaDePagamento(api, "boleto");
  const despesa = await planoDeContas(api, "despesa");
  const id = (await api.post("/financeiro/contas-a-pagar", { descricao: "Internet com comprovante", competencia: COMP, vencimento: DIA_FISCAL, valor: "150,00", plano_conta_id: despesa, forma_pagamento_id: forma, conta_bancaria_id: conta })).id as string;
  const baixas = async () => ((await api.get(`/financeiro/contas-a-pagar/${id}`)).baixas as { valor: string }[]).map((b) => b.valor).sort();
  const arquivo = { name: "comprovante.pdf", mimeType: "application/pdf", buffer: Buffer.from("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n") };

  // o envio do anexo fica preso até o teste mandar a resposta de erro
  let presos = 0;
  let falhar = () => {};
  await page.route(/\/v1\/anexos\?/, async (rota) => {
    if (rota.request().method() !== "POST") return rota.fallback();
    const espera = new Promise<void>((ok) => (falhar = ok));
    presos++;
    await espera;
    await rota.fulfill(respostaProblema(500));
  });

  await entrar(page, api.email, { exato: true, aguardarSaida: true });
  await page.goto(`/financeiro/contas-a-pagar/${id}`);
  const tela = page.viewportSize()!;
  const celular = ehCelularFin(info);
  const valor = page.getByTestId("baixa-valor");
  const confirmar = page.getByTestId("confirmar-baixa");
  const aviso = page.getByText(/A baixa do lançamento nº \d+ foi registrada, mas o comprovante «comprovante\.pdf» não foi anexado/);
  /** O comprovante só é escolhido na vista de celular: no computador e no tablet a janela é estreitada e depois volta. */
  const escolherComprovante = async () => {
    if (!celular) await page.setViewportSize({ width: 390, height: 844 });
    await page.getByLabel("Comprovante da baixa").setInputFiles(arquivo);
    await expect(page.getByTestId("baixa-anexar")).toContainText("comprovante.pdf");
    if (celular) return;
    await page.setViewportSize(tela);
    await expect(page.getByTestId("baixa-comprovante")).toContainText("comprovante.pdf");
  };
  const fecharDuranteOEnvio = async () => {
    await page.keyboard.press("Escape");
    if (celular) await page.getByRole("button", { name: "Sair sem salvar", exact: true }).click();
    await expect(valor).toHaveCount(0);
    await esperarFechamentoDasFolhas(page);
  };

  try {
    // ---- fecha com o envio em andamento: a falha é avisada e a conta se atualiza ----
    await clicarBaixarFin(page);
    await escolherComprovante();
    await valor.fill("50,00");
    await confirmar.click();
    await expect.poll(() => presos).toBe(1);
    await fecharDuranteOEnvio();
    falhar();
    await expect(aviso).toBeVisible();
    expect(await baixas()).toEqual(["50.00"]);

    // a abertura seguinte é uma baixa comum, com o saldo novo, e confirma
    await clicarBaixarFin(page);
    await expect(valor).toHaveValue("100,00");
    await expect(page.getByTestId("baixa-comprovante-falhou")).toHaveCount(0);
    await valor.fill("40,00");
    await confirmar.click();
    await expect(page.getByText(/Baixa parcial registrada · restam R\$\s60,00/)).toBeVisible();
    await expect.poll(baixas).toEqual(["40.00", "50.00"]);
    await expect(valor).toHaveCount(0);
    await esperarFechamentoDasFolhas(page);

    // ---- fecha e reabre a mesma conta com o primeiro envio ainda em andamento ----
    await expect(aviso).toHaveCount(0, { timeout: 20_000 }); // o aviso anterior sai: o próximo é deste envio
    await clicarBaixarFin(page);
    await escolherComprovante();
    await valor.fill("20,00");
    await confirmar.click();
    await expect.poll(() => presos).toBe(2);
    await fecharDuranteOEnvio();
    await clicarBaixarFin(page);
    await expect(confirmar).toBeDisabled();
    falhar();
    await expect(aviso).toBeVisible();
    await expect(page.getByTestId("baixa-comprovante-falhou")).toHaveCount(0);
    await expect(valor).toHaveValue("40,00");
    await expect(confirmar).toBeEnabled();
    await valor.fill("10,00");
    await confirmar.click();
    await expect(page.getByText(/Baixa parcial registrada · restam R\$\s30,00/)).toBeVisible();
    await expect.poll(baixas).toEqual(["10.00", "20.00", "40.00", "50.00"]);
    await expect(valor).toHaveCount(0);
    await esperarFechamentoDasFolhas(page);

    // ---- falha com a janela aberta: fechar não pergunta «Sair sem salvar?», porque a baixa está gravada ----
    await expect(aviso).toHaveCount(0, { timeout: 20_000 });
    await clicarBaixarFin(page);
    await escolherComprovante();
    await valor.fill("5,00");
    await confirmar.click();
    await expect.poll(() => presos).toBe(3);
    falhar();
    const pendente = page.getByTestId("baixa-comprovante-falhou");
    await expect(pendente).toBeVisible();
    await expect(aviso).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(pendente).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Sair sem salvar", exact: true })).toHaveCount(0);
    await esperarFechamentoDasFolhas(page);
    await clicarBaixarFin(page);
    await expect(valor).toHaveValue("25,00");
    await expect.poll(baixas).toEqual(["10.00", "20.00", "40.00", "5.00", "50.00"]);
    expect(presos).toBe(3);
    expect(await api.get(`/anexos?entidade=lancamento&entidade_id=${id}`)).toHaveLength(0);
  } finally {
    falhar();
  }
});
