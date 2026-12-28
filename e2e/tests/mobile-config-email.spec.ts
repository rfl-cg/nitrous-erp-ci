import { expect, test, type BrowserContext, type Page } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { cadastrarEmpresa } from "./helpers/empresa";
import { emailsPara, type ResumoDoEmail } from "./helpers/mailpit";

// CF-08: Configurações › E-mails (SMTP próprio). Roda no desktop e nos perfis de toque.
// O "servidor próprio" é o Mailpit de desenvolvimento: nada sai de verdade. A API enxerga o Mailpit como `mailpit:1025`
// (E2E_SMTP_HOST muda o nome, se a pilha for outra) e o spec lê a caixa dele em E2E_MAILPIT_URL.

const run = Date.now().toString(36);
const smtpHost = process.env.E2E_SMTP_HOST ?? "mailpit";

test.describe.serial("Servidor de e-mail próprio", () => {
  let ctx: BrowserContext;
  let page: Page;
  let admin = "";
  let remetente = "";

  test.beforeAll(async ({ browser }, testInfo) => {
    const sufixo = `${testInfo.project.name}.${run}`;
    admin = `smtp.${sufixo}@nitrous.test`;
    remetente = `contato.${sufixo}@loja.nitrous.test`;
    ctx = await contextoDoPerfil(browser, testInfo);
    page = await ctx.newPage();
    await cadastrarEmpresa(page, `Loja SMTP ${testInfo.project.name} ${run}`, admin, { nome: "Admin SMTP" });
  });
  test.afterAll(async () => {
    await ctx.close();
  });

  /** Primeiro e-mail do Mailpit para o destinatário (espera chegar). */
  async function recebido(para: string) {
    let achado: ResumoDoEmail | undefined;
    await expect
      .poll(
        async () => {
          achado = (await emailsPara(page.request, para)).find((m) => m.Subject === "Teste de e-mail do Nitrous ERP");
          return Number(Boolean(achado));
        },
        { timeout: 20_000 },
      )
      .toBeGreaterThanOrEqual(1);
    return achado!;
  }

  test("abre a tela com o servidor do sistema escolhido", async () => {
    await page.goto("/configuracoes/emails");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText("E-mails");
    await expect(page.getByTestId("email-modo-sistema")).toHaveAttribute("aria-checked", "true");
    await expect(page.getByTestId("email-host")).toHaveCount(0);
  });

  test("preenche o servidor próprio e envia o e-mail de teste ao próprio usuário", async () => {
    await page.getByTestId("email-modo-proprio").click();
    await page.getByTestId("email-host").fill(smtpHost);
    await page.getByTestId("email-porta").fill("1025");
    await page.getByTestId("email-seguranca").selectOption("nenhuma");
    await page.getByTestId("email-remetente").fill(remetente);
    await page.getByTestId("email-remetente-nome").fill("Loja do E2E");
    await page.getByTestId("email-testar").click();
    // a confirmação diz para quem vai o teste
    const dialogo = page.getByRole("dialog", { name: "Enviar e-mail de teste?" });
    await expect(dialogo).toContainText(admin);
    await dialogo.getByRole("button", { name: "Enviar teste" }).click();
    await expect(page.getByTestId("email-aviso")).toContainText(`E-mail de teste enviado para ${admin}`);
    const m = await recebido(admin);
    expect(m.From.Address).toBe(remetente);
    expect(m.From.Name).toBe("Loja do E2E");
    if (perfil(test.info()).toque) await verificaLayout(page); // alvos de 44 px valem para o toque
  });

  test("o teste não salva: ao recarregar continua o servidor do sistema", async () => {
    await page.reload();
    await expect(page.getByTestId("email-modo-sistema")).toHaveAttribute("aria-checked", "true");
  });

  test("servidor que não responde mostra o motivo, sem esconder e sem cair no sistema", async () => {
    await page.getByTestId("email-modo-proprio").click();
    await page.getByTestId("email-host").fill(smtpHost);
    await page.getByTestId("email-porta").fill("1");
    await page.getByTestId("email-seguranca").selectOption("nenhuma");
    await page.getByTestId("email-remetente").fill(remetente);
    await page.getByTestId("email-testar").click();
    await page.getByRole("dialog", { name: "Enviar e-mail de teste?" }).getByRole("button", { name: "Enviar teste" }).click();
    await expect(page.getByTestId("email-aviso")).toContainText("O teste falhou");
    await expect(page.getByTestId("email-aviso")).toContainText("servidor de e-mail da empresa");
  });

  test("campos inválidos mostram o erro no campo", async () => {
    await page.getByTestId("email-remetente").fill("isto não é e-mail");
    await page.getByTestId("email-salvar").click();
    await expect(page.getByText("Informe um e-mail de remetente válido.")).toBeVisible();
  });

  test("salva, recarrega e os dados continuam (sem senha na tela)", async () => {
    await page.getByTestId("email-porta").fill("1025");
    await page.getByTestId("email-remetente").fill(remetente);
    await page.getByTestId("email-salvar").click();
    await expect(page.getByText("passam a ser enviados pelo seu servidor")).toBeVisible();
    await page.reload();
    await expect(page.getByTestId("email-modo-proprio")).toHaveAttribute("aria-checked", "true");
    await expect(page.getByTestId("email-host")).toHaveValue(smtpHost);
    await expect(page.getByTestId("email-remetente")).toHaveValue(remetente);
    await expect(page.getByTestId("email-senha")).toHaveValue("");
    if (perfil(test.info()).toque) await verificaLayout(page); // alvos de 44 px valem para o toque
  });

  test("volta ao servidor do sistema", async () => {
    await page.getByTestId("email-modo-sistema").click();
    await page.getByTestId("email-salvar").click();
    await expect(page.getByText("passam a ser enviados pelo servidor do sistema")).toBeVisible();
    await page.reload();
    await expect(page.getByTestId("email-modo-sistema")).toHaveAttribute("aria-checked", "true");
  });
});
