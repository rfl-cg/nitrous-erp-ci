import { mkdirSync } from "node:fs";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { conferirLayout, criarDono, descartarPreenchido, entrarNoConsole, irPara } from "./helpers/console";
import { aplicarTema, capturaInteira, semRolagemLateral } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// CD-38: saúde dos clientes no console. O registro de contato é de verdade; os dados extremos são simulados no navegador.

const LISTA = /\/v1\/plataforma\/clientes\/saude\?/;
const CONTATOS = /\/v1\/plataforma\/clientes\/[0-9a-f-]+\/contatos/;
const LONGO = "Comércio de Materiais de Construção e Acabamentos Irmãos Albuquerque de Teste Ltda";

async function abrirTela(page: Page, request: Parameters<typeof criarDono>[1], info: TestInfo) {
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /Saúde dos clientes/);
  await expect(page.getByRole("heading", { level: 1, name: "Saúde dos clientes" })).toBeVisible();
}

// imagens para conferência (o espelho guarda test-results/telas), claro e escuro
async function fotos(page: Page, nome: string) {
  mkdirSync("test-results/telas", { recursive: true });
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a instanceof CSSTransition).map((a) => a.finished.catch(() => undefined))));
    await capturaInteira(page, `test-results/telas/cd38-${page.viewportSize()!.width}-${nome}-${tema}.png`);
  }
  await aplicarTema(page, "light");
}

test("registrar contato confere o resumo, pergunta antes de descartar e guarda no histórico", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await abrirTela(page, request, info);
  await expect(page.getByRole("heading", { name: "Cálculo da nota" })).toBeVisible();
  await page.getByRole("button", { name: /^Todas/ }).click();
  // a empresa do próprio dono, cadastrada neste perfil
  await page.getByRole("searchbox", { name: "Buscar empresa" }).fill(`Dono ${info.project.name} `);
  const botao = page.getByRole("button", { name: new RegExp(`^Registrar contato com Dono ${info.project.name} `) }).first();
  await botao.click();
  const m = page.getByRole("dialog", { name: "Registrar contato" });
  const resumo = m.getByLabel("Resumo do contato");
  await m.getByRole("button", { name: "Salvar contato" }).click();
  await expect(m.getByText("Informe o resumo do contato, com pelo menos 10 caracteres.")).toBeVisible();
  await expect(resumo).toBeFocused();

  const texto = `Ligação de acompanhamento ${info.project.name} ${Date.now().toString(36)}`;
  await resumo.fill(texto);
  // o botão voltar com dados digitados pergunta antes
  await page.goBack();
  await expect(m.getByRole("alertdialog", { name: "Descartar o que foi preenchido?" })).toBeVisible();
  await m.getByRole("button", { name: "Continuar preenchendo" }).click();
  await expect(resumo).toHaveValue(texto);
  await m.getByRole("button", { name: "Salvar contato" }).click();
  await expect(page.getByText("Contato registrado", { exact: true })).toBeVisible();
  await expect(m).toBeHidden();

  await botao.click();
  await expect(m.getByText(texto)).toBeVisible();
  await resumo.fill("anotação que será descartada");
  await m.getByRole("button", { name: "Cancelar" }).click();
  await descartarPreenchido(m);
  await expect(m).toBeHidden();
});

test("nome longo e muitos motivos cabem na tela, e a falha ao salvar mantém o que foi digitado", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const empresa = (n: number, extra: Record<string, unknown>) => ({ empresa_id: `0f8fad5b-d9cb-469f-a165-70867728950${n}`, situacao: "ativa", criada_em: "2025-01-10T12:00:00Z", ...extra });
  await page.route(LISTA, (rota) => rota.fulfill({
    json: {
      items: [
        empresa(1, { empresa: LONGO, nota: 0, faixa: "risco", motivos: ["Uso do sistema parado há 14 dias", "Certificado digital vencido", "Teste encerrado", "Sem primeira venda", "Chamado de suporte aguardando resposta", "WhatsApp desconectado"], proxima_acao: "Ligação", proximo_contato: "2031-03-12" }),
        empresa(2, { empresa: "Z", nota: 64, faixa: "atencao", motivos: ["WhatsApp desconectado"], proxima_acao: "Aviso" }),
        empresa(3, { empresa: "semespacoalgumnonomedaempresadetestemuitocomprida", nota: 100, faixa: "boa", motivos: [], ultimo_acesso: "2026-12-01T12:00:00Z" }),
      ],
      total: 60, page: 1, per_page: 25, contagem: { hoje: 60, risco: 1, todos: 1234 }, regras: [{ motivo: "Uso do sistema parado nos últimos 14 dias", pontos: 40 }],
    },
  }));
  await page.route(CONTATOS, (rota) => rota.request().method() === "POST"
    ? rota.fulfill({ status: 409, json: { status: 409, detail: "Este identificador já foi usado em outro contato. Abra o formulário novamente." } })
    : rota.fulfill({ json: { items: [], total: 0, page: 1, per_page: 20 } }));
  await abrirTela(page, request, info);
  await expect(page.getByText(LONGO)).toBeVisible();
  await expect(page.getByText("Página 1 de 3")).toBeVisible();
  await expect(page.getByText("Sem pendências")).toBeVisible();
  await conferirLayout(page, info, "saude");
  await semRolagemLateral(page, { mensagem: "saúde com dados extremos", tolerancia: 1 });
  await fotos(page, "saude");
  // larguras de computador pedidas pelo projeto; os perfis de toque já usam a própria largura
  const janela = page.viewportSize()!;
  if (!info.project.use.hasTouch) {
    for (const width of [1920, 1366]) {
      await page.setViewportSize({ width, height: width === 1920 ? 1080 : 768 });
      await semRolagemLateral(page, { mensagem: `saúde em ${width} px`, tolerancia: 1 });
      await fotos(page, "saude");
    }
    await page.setViewportSize(janela);
  }

  await page.getByRole("button", { name: `Registrar contato com ${LONGO}` }).click();
  const m = page.getByRole("dialog", { name: "Registrar contato" });
  await expect(m.getByText("Nenhum contato registrado.")).toBeVisible();
  await m.getByLabel("Resumo do contato").fill("Conversa sobre o certificado digital.");
  await m.getByRole("button", { name: "Salvar contato" }).click();
  await expect(m.getByRole("alert")).toContainText("já foi usado em outro contato");
  await expect(m.getByLabel("Resumo do contato")).toHaveValue("Conversa sobre o certificado digital.");
  await fotos(page, "saude-contato");
  if (!info.project.use.hasTouch) {
    for (const width of [1920, 1366]) {
      await page.setViewportSize({ width, height: width === 1920 ? 1080 : 768 });
      await semRolagemLateral(page, { mensagem: `registrar contato em ${width} px`, tolerancia: 1 });
      await fotos(page, "saude-contato");
    }
  }
});

// lista simulada de uma empresa só, para os casos que dependem do que o servidor devolve depois
const UMA = { empresa_id: "0f8fad5b-d9cb-469f-a165-708677289509", empresa: "Loja de Teste", situacao: "ativa", criada_em: "2025-01-10T12:00:00Z", nota: 40, faixa: "atencao", motivos: ["WhatsApp desconectado"] };
const lista = (items: unknown[], total: number, page = 1) => ({ items, total, page, per_page: 25, contagem: { hoje: total, risco: 0, todos: total }, regras: [] });

test("tentar carregar o histórico de novo não envia o contato", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  let consultas = 0;
  let envios = 0;
  await page.route(LISTA, (rota) => rota.fulfill({ json: lista([UMA], 1) }));
  await page.route(CONTATOS, (rota) => {
    if (rota.request().method() === "POST") {
      envios++;
      return rota.fulfill({ status: 201, json: {} });
    }
    consultas++;
    return rota.fulfill({ status: 500, json: { status: 500, detail: "Falha simulada." } });
  });
  await abrirTela(page, request, info);
  await page.getByRole("button", { name: `Registrar contato com ${UMA.empresa}` }).click();
  const m = page.getByRole("dialog", { name: "Registrar contato" });
  await m.getByLabel("Resumo do contato").fill("Anotação ainda pela metade.");
  const antes = consultas;
  await m.getByRole("button", { name: "Tentar novamente" }).click();
  await expect.poll(() => consultas).toBeGreaterThan(antes);
  await expect(m.getByLabel("Resumo do contato")).toHaveValue("Anotação ainda pela metade.");
  expect(envios).toBe(0);
  // Enter num campo salva o contato: o botão de recarregar o histórico não é o envio do formulário
  await expect(m.getByRole("button", { name: "Tentar novamente" })).toBeVisible();
  await m.getByLabel("Próximo contato (opcional)").press("Enter");
  await expect.poll(() => envios).toBe(1);
  await expect(m).toBeHidden();
});

test("página que ficou sem empresas volta para a última com conteúdo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await page.route(LISTA, (rota) => {
    const n = Number(new URL(rota.request().url()).searchParams.get("page"));
    // a segunda empresa da página 2 recebeu contato: sobraram 25, todas na página 1
    return rota.fulfill({ json: n === 1 ? lista([UMA], 26) : lista([], 25, n) });
  });
  await abrirTela(page, request, info);
  await page.getByRole("button", { name: "Próxima" }).click();
  await expect(page.getByText(UMA.empresa, { exact: true })).toBeVisible();
  await expect(page).not.toHaveURL(/pagina=/);
});

test("depois de registrar o contato o foco vai para o título da tela", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  let registrado = false;
  await page.route(LISTA, (rota) => rota.fulfill({ json: registrado ? lista([], 0) : lista([UMA], 1) }));
  await page.route(CONTATOS, (rota) => {
    if (rota.request().method() !== "POST") return rota.fulfill({ json: { items: [], total: 0, page: 1, per_page: 20 } });
    registrado = true;
    return rota.fulfill({ status: 201, json: {} });
  });
  await abrirTela(page, request, info);
  await page.getByRole("button", { name: `Registrar contato com ${UMA.empresa}` }).click();
  const m = page.getByRole("dialog", { name: "Registrar contato" });
  await m.getByLabel("Resumo do contato").fill("Conversa sobre o WhatsApp.");
  await m.getByRole("button", { name: "Salvar contato" }).click();
  await expect(page.getByText("Nenhum contato sugerido para hoje")).toBeVisible();
  await expect(page.getByRole("heading", { level: 1, name: "Saúde dos clientes" })).toBeFocused();
});
