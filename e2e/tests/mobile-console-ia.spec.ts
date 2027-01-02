import { expect, test, type Page } from "@playwright/test";
import { respostaProblema } from "./helpers/falhar-rota";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { semRolagemLateral } from "./helpers/layout";
import { dobrarTexto, fotografar } from "./helpers/telas";
import { TEMPO } from "./helpers/tempos";

// CD-41: gasto com IA, tetos e desligamentos no console. Os dados do mês são simulados no navegador; o estado vazio e a gravação são do
// servidor de teste. Nenhuma chamada a provedor de IA.

const EMPRESA_LONGA = "Comercial de Materiais de Construção e Acabamentos Nossa Senhora da Conceição Aparecida Ltda";

const dias = Array.from({ length: 14 }, (_, i) => ({ dia: `2026-12-${String(i + 1).padStart(2, "0")}`, funcoes: { assistente: 1 + (i % 4), atendimento: 0.5, ler_pedido: 0.3, voz: 0.1 } }));
const funcao = (codigo: string, nome: string, mes_usd: number, parada = false) => ({ codigo, nome, mes_usd, chamadas: Math.round(mes_usd * 100), parada, controlavel: true });

const cheio = {
  mes: "2026-12", gasto_mes_usd: 214.6, previsao_usd: 236.4, chamadas: 7150, custo_resposta_usd: 0.03, avaliadas: 50, aprovadas_pct: 96,
  limites: { teto_mensal_usd: 400, parada_total: false, funcoes_paradas: ["resumo"], versao: 4 },
  funcoes: [funcao("assistente", "Assistente", 118.3), funcao("atendimento", "Atendimento no WhatsApp", 37.4), funcao("ler_pedido", "Leitura de pedido por foto ou PDF", 58.9), funcao("resumo", "Resumo diário", 0, true)],
  modelos: [{ modelo: "modelo-com-um-nome-muito-comprido-sem-espaco-nenhum-para-quebrar-20261201", mes_usd: 150, chamadas: 5000 }, { modelo: "", mes_usd: 64.6, chamadas: 2150 }],
  empresas: [
    { empresa_id: "0190a000-0000-7000-8000-000000000001", empresa: EMPRESA_LONGA, mes_usd: 61.2, teto_empresa_usd: 1, teto_sistema_usd: 0.5, teto_valido_usd: 0.5, versao: 2 },
    { empresa_id: "0190a000-0000-7000-8000-000000000002", empresa: "Papelaria Central", mes_usd: 0, teto_empresa_usd: 1, teto_valido_usd: 1, versao: 0 },
  ],
  por_dia: dias,
};

// sem fonte: nada é inventado
const vazio = {
  mes: "2027-01", gasto_mes_usd: 0, chamadas: 0, avaliadas: 0, limites: { parada_total: false, funcoes_paradas: [], versao: 0 },
  funcoes: [funcao("assistente", "Assistente", 0)], modelos: [], empresas: [], por_dia: dias.map((d) => ({ dia: d.dia, funcoes: {} })),
};

async function abrir(page: Page) {
  await irPara(page, /IA e mensagens/);
  await expect(page.getByRole("heading", { level: 1, name: "IA e mensagens", exact: true })).toBeVisible();
}

async function confirmar(page: Page, botao: string, motivo = "Ajuste de gasto com IA no teste") {
  const janela = page.getByRole("dialog");
  await janela.getByRole("textbox", { name: /Motivo/ }).fill(motivo);
  await janela.getByRole("button", { name: botao, exact: true }).click();
  await expect(janela).toHaveCount(0);
}

test("o mês mostra gasto, funções, modelos e empresas, cabe na janela e envia a alteração com a versão lida", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const envios: { url: string; corpo: Record<string, unknown> }[] = [];
  await page.route("**/v1/plataforma/ia-consumo", (r) => r.fulfill({ json: cheio }));
  await page.route("**/v1/plataforma/ia-limites**", (r) => {
    envios.push({ url: r.request().url(), corpo: r.request().postDataJSON() });
    return r.fulfill({ json: cheio });
  });
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await abrir(page);

  await expect(page.getByText("Gasto com IA em dezembro de 2026")).toBeVisible();
  await expect(page.getByText("Previsão para o mês: US$ 236,40")).toBeVisible();
  await expect(page.getByText("96%")).toBeVisible();
  await expect(page.getByText(EMPRESA_LONGA)).toBeVisible();
  await expect(page.getByText("Modelo não informado")).toBeVisible();
  await expect(page.getByRole("switch", { name: "Função ativa: Resumo diário" })).not.toBeChecked();
  await conferirLayout(page, info, "ia-cheio");
  await fotografar(page, info.project.name, "cd41-cheio");

  // teto mensal: motivo obrigatório; Enter no campo não confirma
  await page.getByRole("button", { name: "Alterar teto mensal" }).click();
  const janela = page.getByRole("dialog");
  const campo = janela.getByRole("textbox", { name: /Teto mensal/ });
  await expect(campo).toHaveValue("400");
  await campo.fill("500,50");
  await campo.press("Enter");
  await expect(janela).toBeVisible();
  expect(envios).toHaveLength(0);
  await fotografar(page, info.project.name, "cd41-teto", false);
  await confirmar(page, "Salvar teto");
  expect(envios[0].corpo).toMatchObject({ teto_mensal_usd: 500.5, versao: 4, parada_total: false, funcoes_paradas: ["resumo"] });

  await page.getByRole("button", { name: `Alterar teto do sistema: ${EMPRESA_LONGA}` }).click();
  await page.getByRole("dialog").getByRole("textbox", { name: /Teto diário/ }).fill("");
  await confirmar(page, "Salvar teto");
  expect(envios[1].url).toContain("/ia-limites/empresas/0190a000-0000-7000-8000-000000000001");
  expect(envios[1].corpo).toMatchObject({ versao: 2 });
  expect(envios[1].corpo).not.toHaveProperty("teto_diario_usd");

  await page.getByRole("button", { name: "Parar toda a IA" }).click();
  await expect(page.getByRole("dialog")).toContainText("deixam de usar IA em todas as empresas");
  await confirmar(page, "Parar toda a IA");
  expect(envios[2].corpo).toMatchObject({ parada_total: true, teto_mensal_usd: 400 });

  await page.getByRole("button", { name: "Mostrar todas as empresas" }).click();
  await expect(page.getByText("Papelaria Central")).toBeVisible();

  await dobrarTexto(page);
  await fotografar(page, info.project.name, "cd41-texto200");
  await semRolagemLateral(page, { mensagem: "IA com texto em 200%" });
  // o botão da tabela continua inteiro e, no computador, sem precisar rolar o quadro
  const botao = page.getByRole("button", { name: /^Alterar teto do sistema:/ }).first();
  const medida = await botao.evaluate((b) => ({ inteiro: b.scrollWidth <= b.clientWidth + 1, sobra: b.getBoundingClientRect().right - b.closest(".tw")!.getBoundingClientRect().right }));
  expect(medida.inteiro).toBe(true);
  if (!info.project.use.isMobile && page.viewportSize()!.width >= 1280) expect(medida.sobra).toBeLessThanOrEqual(1);
});

// A janela confirma o que mostrava quando abriu: nem a recarga automática nem o 409 trocam a pergunta ou a versão enviada.
test("a confirmação aberta não muda com a recarga e um 409 manda conferir de novo", async ({ page, request }, info) => {
  let atual = cheio;
  const envios: Record<string, unknown>[] = [];
  await page.clock.install();
  await page.route("**/v1/plataforma/ia-consumo", (r) => r.fulfill({ json: atual }));
  await page.route("**/v1/plataforma/ia-limites", (r) => {
    envios.push(r.request().postDataJSON());
    return r.fulfill(respostaProblema(409, "Conflict", { detail: "Estes limites foram alterados em outra tela. Confira os valores atuais e confirme novamente." }));
  });
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await abrir(page);

  await page.getByRole("button", { name: "Parar toda a IA" }).click();
  const janela = page.getByRole("dialog");
  // outra tela parou a IA enquanto a janela estava aberta; a recarga de 120 s traz a versão 5
  atual = { ...cheio, limites: { ...cheio.limites, parada_total: true, versao: 5 } };
  const recarga = page.waitForResponse("**/v1/plataforma/ia-consumo");
  await page.clock.fastForward(125_000);
  await recarga;
  await expect(page.getByText("Toda a IA está desativada em todas as empresas.")).toBeVisible();
  await expect(janela.getByRole("heading", { name: "Parar toda a IA" })).toBeVisible();
  await confirmar(page, "Parar toda a IA");
  expect(envios).toHaveLength(1);
  expect(envios[0]).toMatchObject({ parada_total: true, versao: 4 });
  await expect(page.getByRole("alert").filter({ hasText: "alterados em outra tela" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Reativar toda a IA" })).toBeVisible();
});

test("sem dados, o que não foi medido aparece como não informado", async ({ page, request }, info) => {
  await page.route("**/v1/plataforma/ia-consumo", (r) => r.fulfill({ json: vazio }));
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await abrir(page);
  await expect(page.getByText("Previsão disponível a partir do dia 3")).toBeVisible();
  await expect(page.getByText("Sem teto").first()).toBeVisible();
  await expect(page.getByText("Nenhuma avaliação no mês")).toBeVisible();
  await expect(page.getByText("Nenhuma resposta no mês")).toBeVisible();
  await expect(page.getByText("Nenhuma empresa usou IA neste mês.", { exact: false })).toBeVisible();
  await conferirLayout(page, info, "ia-vazio");
  await fotografar(page, info.project.name, "cd41-vazio");
});

test("com o servidor, altera o teto e desativa uma função, e volta ao que era", async ({ page, request }, info) => {
  // limite de TODAS as empresas no banco comum da rodada: uma largura só grava, as outras já cobrem a tela acima
  const janela = page.viewportSize();
  test.skip(!!info.project.use.isMobile || (janela?.width ?? 0) < 1280, "gravação real só na largura de computador");
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await abrir(page);
  await expect(page.getByText(/^Gasto com IA em /)).toBeVisible();

  const teto = async (valor: string) => {
    await page.getByRole("button", { name: "Alterar teto mensal" }).click();
    await page.getByRole("dialog").getByRole("textbox", { name: /Teto mensal/ }).fill(valor);
    await confirmar(page, "Salvar teto");
  };
  // um teto muito alto não limita os demais testes
  await teto("900000");
  await expect(page.getByText("US$ 900.000,00")).toBeVisible();

  const chave = page.getByRole("switch", { name: "Função ativa: Resumo diário" });
  await chave.click();
  await confirmar(page, "Desativar função");
  await expect(chave).not.toBeChecked();
  await page.reload();
  await abrir(page);
  await expect(chave).not.toBeChecked();

  await chave.click();
  await confirmar(page, "Ativar função");
  await expect(chave).toBeChecked();
  await teto("");
  await expect(page.getByText("Sem teto").first()).toBeVisible();
});
