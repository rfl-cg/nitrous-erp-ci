import { mkdirSync } from "node:fs";
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara, descartarPreenchido } from "./helpers/console";
import { aplicarTema, capturaInteira } from "./helpers/layout";
import { TEMPO } from "./helpers/tempos";

// REG-07 e CD-43: os quadros de alertas do console. O estado inicial é o da API de verdade; os demais são simulados no navegador.

const ALERTAS = /\/v1\/plataforma\/alertas$/;
const EMPRESA = "0f8fad5b-d9cb-469f-a165-70867728950e";

const estado = (extra: Record<string, unknown> = {}) => ({
  versao: 3,
  itens: [
    { codigo: "backup", nome: "Backup não concluído", descricao: "Backup do banco ausente ou atrasado.", ativo: true, grave: true },
    { codigo: "exclusao", nome: "Exclusão em grande quantidade", descricao: "50 exclusões ou mais pela mesma pessoa, na mesma empresa, em 10 minutos.", ativo: true, grave: true },
  ],
  push: { ligado: false, disponivel: true },
  whatsapp: { ligado: false, disponivel: false, motivo: "Nenhum celular confirmado na sua conta. Confirme o celular no ERP, em Minha conta." },
  silencio: true, silencio_de: 22, silencio_ate: 7,
  email: { configurado: true, alertas: true, resumo_ativo: false, resumo_hora: 8 },
  chave_push: "", aparelhos: [],
  recentes: [
    { nivel: "critico", titulo: "Exclusão em grande quantidade", detalhe: "Comércio de teste com um nome bastante comprido para conferir a quebra: 50 exclusões por uma mesma pessoa em 10 minutos.", quando: "2026-12-01T12:00:00Z", destino: `#logs?empresa=${EMPRESA}&periodo=30d&tipo=alteracoes` },
    { nivel: "atencao", titulo: "Erro novo em produção", detalhe: "Problema TESTE-1 no Sentry.", quando: "2026-12-01T11:00:00Z", resolvido_em: "2026-12-01T11:30:00Z", destino: "#erros", issue_url: "https://github.com/exemplo/exemplo/issues/1" },
  ],
  ...extra,
});

async function abrirTela(page: Page, request: Parameters<typeof criarDono>[1], info: TestInfo) {
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /Alertas e resumo diário/);
  await expect(page.getByRole("heading", { level: 1, name: "Alertas e resumo diário" })).toBeVisible();
}

// imagens para conferência (o espelho guarda test-results/telas), claro e escuro
async function fotos(page: Page, nome: string) {
  mkdirSync("test-results/telas", { recursive: true });
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await page.evaluate(() => Promise.all(document.getAnimations().filter((a) => a instanceof CSSTransition).map((a) => a.finished.catch(() => undefined))));
    await capturaInteira(page, `test-results/telas/reg07-${page.viewportSize()!.width}-${nome}-${tema}.png`);
  }
  await aplicarTema(page, "light");
}

test("o envio nasce desligado; salvar um item pede motivo e o teste diz que nada saiu", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await abrirTela(page, request, info);
  for (const canal of ["push", "whatsapp"]) {
    const linha = page.locator(`[data-canal="${canal}"]`);
    // desligado, ou «Indisponível» sem chave quando o ambiente não tem o canal
    await expect(linha.getByRole("switch", { checked: false }).or(linha.getByText("Indisponível", { exact: true }))).toBeVisible();
  }
  await conferirLayout(page, info, "alertas");

  const ideia = page.getByRole("switch", { name: "Nova ideia recebida" });
  const antes = await ideia.getAttribute("aria-checked");
  const depois = antes === "true" ? "false" : "true";
  await ideia.click();
  await page.getByRole("button", { name: "Salvar alertas" }).click();
  const m = page.getByRole("dialog", { name: "Salvar alertas" });
  await m.getByRole("button", { name: "Salvar", exact: true }).click();
  await expect(m.getByText(/pelo menos 10 caracteres/)).toBeVisible();
  await m.getByLabel(/Motivo/).fill("conferir a gravação dos alertas");
  await m.getByRole("button", { name: "Salvar", exact: true }).click();
  await expect(page.getByText("Alertas salvos", { exact: true })).toBeVisible();
  await page.reload();
  await expect(ideia).toHaveAttribute("aria-checked", depois);

  await page.getByRole("button", { name: "Enviar alerta de teste" }).click();
  const t = page.getByRole("dialog", { name: "Enviar alerta de teste" });
  await t.getByLabel(/Motivo/).fill("conferir os canais desligados");
  await t.getByRole("button", { name: "Enviar teste" }).click();
  const resultado = page.getByRole("status", { name: "Resultado do teste" });
  await expect(resultado).toContainText("Notificação no telefone desligada: nada foi enviado.");
  await expect(resultado).toContainText("WhatsApp desligado: nada foi enviado.");

  // a pilha é compartilhada: a preferência volta ao que era
  await ideia.click();
  await page.getByRole("button", { name: "Salvar alertas" }).click();
  await m.getByLabel(/Motivo/).fill("restaurar a preferência anterior");
  await m.getByRole("button", { name: "Salvar", exact: true }).click();
  await expect(m).toBeHidden();
  await expect(ideia).toHaveAttribute("aria-checked", antes!);
});

test("versão antiga recusada, canal indisponível sem chave e o alerta recente abre os registros", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  let versao = 3;
  await page.route(ALERTAS, (rota) => {
    if (rota.request().method() === "PUT") {
      versao = 4;
      return rota.fulfill({ status: 409, json: { status: 409, detail: "Os alertas foram alterados em outra janela. Recarregue a página para ver a versão atual." } });
    }
    return rota.fulfill({ json: estado({ versao, silencio: versao === 3 }) });
  });
  await abrirTela(page, request, info);
  await expect(page.getByRole("switch", { name: "WhatsApp", exact: true })).toHaveCount(0);
  await expect(page.getByText("Indisponível", { exact: true })).toBeVisible();
  await expect(page.getByText("Nenhum celular confirmado na sua conta.", { exact: false })).toBeVisible();
  await expect(page.getByText("No iPhone, adicione o console à tela de início para receber.")).toBeVisible();
  await expect(page.getByRole("link", { name: "Abrir issue no GitHub" })).toHaveAttribute("href", /issues\/1$/);
  await conferirLayout(page, info, "alertas-com-dados");
  await fotos(page, "alertas");

  const exclusao = page.getByRole("switch", { name: "Exclusão em grande quantidade" });
  await exclusao.click();
  await page.getByRole("button", { name: "Salvar alertas" }).click();
  const m = page.getByRole("dialog", { name: "Salvar alertas" });
  await m.getByLabel(/Motivo/).fill("gravar por cima de outra janela");
  await m.getByRole("button", { name: "Salvar", exact: true }).click();
  await expect(m.getByRole("alert")).toContainText("alterados em outra janela");
  await m.getByRole("button", { name: "Cancelar" }).click();
  await descartarPreenchido(m);
  // a tela volta ao que está no servidor
  await expect(page.getByRole("switch", { name: "Horário de silêncio" })).toHaveAttribute("aria-checked", "false");
  await expect(exclusao).toHaveAttribute("aria-checked", "true");

  await page.getByRole("link", { name: "Abrir registros" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Central de registros" })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`#logs\\?.*empresa=${EMPRESA}`));
});
