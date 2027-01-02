import { expect, test, type Page } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { travarWhatsApp } from "./helpers/trava-whatsapp";
import { TEMPO } from "./helpers/tempos";
import { simularAreaDeTransferencia } from "./helpers/area-de-transferencia";
import { avisoDeSucesso } from "./helpers/aviso";
import { respostaProblema } from "./helpers/falhar-rota";

// CD-36: WhatsApp no console do dono. Nada é enviado: o estado do número e das empresas vem por page.route, e a pausa
// (que vale para a API inteira) é ligada e desligada de verdade sob a trava do WhatsApp simulado.
const PNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhWpOigAAAABJRU5ErkJggg==";

const dias = Array.from({ length: 14 }, (_, i) => ({ dia: `2027-01-${String(i + 1).padStart(2, "0")}`, entregues: i, sem_confirmacao: 1, falhas: i === 13 ? 2 : 0 }));
const numeros = {
  empresas: [
    { empresa: "Loja Demonstração Desconectada", situacao: "desconectado", desde: "2027-01-01T12:00:00Z", enviadas_hoje: 4, falhas_hoje: 2 },
    { empresa: "Comércio de Nome Muito Comprido para Conferir a Quebra da Linha na Tela Pequena Ltda", situacao: "sem_informacao", enviadas_hoje: 0, falhas_hoje: 0 },
    { empresa: "Loja Demonstração Conectada", situacao: "conectado", desde: "2027-01-01T12:00:00Z", enviadas_hoje: 12, falhas_hoje: 0 },
  ],
  enviadas_hoje: 16, falhas_hoje: 2, na_fila: 3, dias, envio_real: false,
  limites: { por_minuto: 20, por_dia: 300, por_contato_dia: 3, teto_numeros: 20 },
  pausa: { pausado: false, versao: 0 },
};

async function abrir(page: Page) {
  await irPara(page, "WhatsApp");
  await expect(page.getByRole("heading", { level: 1, name: "WhatsApp" })).toBeVisible();
}

test.describe("Console: WhatsApp", () => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);

  test("sem envio real no servidor: a tela informa, e a pausa liga e desliga", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    await entrarNoConsole(page, email, segredo);
    const solta = await travarWhatsApp(true, `console-wa-${info.project.name}`);
    const chave = page.getByRole("switch", { name: "Pausar envios automáticos" });
    try {
      await abrir(page);
      await expect(page.getByText("Envio real desativado no servidor")).toBeVisible();
      await expect(page.getByRole("heading", { name: /Conectar o número do Nitrous/ })).toBeVisible();
      await expect(page.getByRole("heading", { name: /Números das empresas/ })).toBeVisible();
      await expect(page.getByText("Estado do número")).toBeVisible();
      await expect(page.getByText("WA-03")).toHaveCount(0);
      await conferirLayout(page, info, "whatsapp");

      await expect(chave).toHaveAttribute("aria-checked", "false");
      await chave.click();
      const dialogo = page.getByRole("dialog");
      await expect(dialogo.getByRole("heading", { name: "Pausar envios automáticos" })).toBeVisible();
      await dialogo.getByRole("button", { name: "Pausar envios" }).click();
      await expect(dialogo.getByText("Informe o motivo, com pelo menos 10 caracteres.")).toBeVisible();
      await dialogo.getByLabel(/Motivo/).fill("teste de ponta a ponta da pausa");
      await dialogo.getByRole("button", { name: "Pausar envios" }).click();
      await expect(chave).toHaveAttribute("aria-checked", "true");
      await expect(page.getByText(/Envios pausados desde/)).toBeVisible();

      await chave.click();
      await expect(dialogo.getByText(/lembretes de cobrança de contas pagas, canceladas ou alteradas/)).toBeVisible();
      await dialogo.getByLabel(/Motivo/).fill("fim do teste de ponta a ponta");
      await dialogo.getByRole("button", { name: "Retomar envios" }).click();
      await expect(chave).toHaveAttribute("aria-checked", "false");
      await expect(page.getByText(/Envios pausados desde/)).toHaveCount(0);
    } finally {
      // a pausa vale para a API inteira: se o teste parou no meio, retoma antes de soltar a trava
      if ((await chave.getAttribute("aria-checked").catch(() => null)) === "true") {
        await page.reload().catch(() => {});
        await chave.click().catch(() => {});
        await page.getByRole("dialog").getByLabel(/Motivo/).fill("retomada depois de falha no teste").catch(() => {});
        await page.getByRole("dialog").getByRole("button", { name: "Retomar envios" }).click().catch(() => {});
      }
      solta();
    }
  });

  test("números das empresas, aviso para copiar e conexão do número do Nitrous", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    const area = await simularAreaDeTransferencia(page);
    let situacao = "desconectado";
    let recusa = true;
    await page.route((u) => u.pathname === "/v1/plataforma/whatsapp-numeros", (r) => r.fulfill({ json: numeros }));
    await page.route((u) => u.pathname === "/v1/plataforma/whatsapp", (r) => r.fulfill({ json: { disponivel: true, provedor: "evolution", situacao, conectado: situacao === "conectado" } }));
    await page.route((u) => u.pathname === "/v1/plataforma/whatsapp/conectar", (r) => {
      if (recusa) {
        recusa = false;
        return r.fulfill(respostaProblema(422, "Dados inválidos", { errors: [{ location: "body.codigo", message: "Código inválido." }] }));
      }
      situacao = "conectando";
      return r.fulfill({ json: { situacao, imagem: PNG, codigo: "" } });
    });
    await page.route((u) => u.pathname === "/v1/plataforma/whatsapp/desconectar", (r) => {
      situacao = "desconectado";
      return r.fulfill({ status: 204 });
    });
    await entrarNoConsole(page, email, segredo);
    await abrir(page);

    // o número do Nitrous entra na conta: 1 conectado de 4
    await expect(page.locator(".kpi", { hasText: "Números conectados" })).toContainText("1 de 4");
    await expect(page.locator(".kpi", { hasText: "Números conectados" })).toContainText("1 sem informação");
    const linha = page.getByRole("row", { name: /Loja Demonstração Desconectada/ });
    await expect(linha).toContainText("Desconectado");
    await expect(page.getByRole("button", { name: /Copiar aviso para/ })).toHaveCount(1);
    await linha.getByRole("button", { name: /Copiar aviso para/ }).click();
    await expect(avisoDeSucesso(page, "Aviso copiado")).toBeVisible();
    expect(await area.copiados()).toEqual(["O número de WhatsApp da empresa está desconectado no Nitrous. Acesse Configurações › Canais de mensagem e conecte novamente."]);
    await conferirLayout(page, info, "whatsapp-empresas");

    await page.getByRole("button", { name: "Conectar número" }).click();
    const dialogo = page.getByRole("dialog");
    await dialogo.getByRole("button", { name: "Gerar QR Code" }).click();
    await expect(dialogo.getByText("Informe a sua senha.")).toBeVisible();
    await expect(dialogo.getByLabel("Sua senha")).toBeFocused();
    await dialogo.getByLabel("Sua senha").fill("senha-do-teste-123");
    await dialogo.getByLabel("Código do autenticador").fill("000000");
    await dialogo.getByRole("button", { name: "Gerar QR Code" }).click();
    await expect(dialogo.getByText("Código inválido.")).toBeVisible();
    await expect(dialogo.getByLabel("Código do autenticador")).toBeFocused();
    await dialogo.getByLabel("Código do autenticador").fill("111111");
    await dialogo.getByLabel("Código do autenticador").press("Enter");
    await expect(page.getByRole("img", { name: "QR Code para conectar o número do Nitrous" })).toBeVisible();
    await conferirLayout(page, info, "whatsapp-qr");

    situacao = "conectado";
    await expect(avisoDeSucesso(page, "Número conectado.")).toBeVisible({ timeout: 15_000 });
    await expect(page.getByRole("img", { name: "QR Code para conectar o número do Nitrous" })).toHaveCount(0);

    await page.getByRole("button", { name: "Desconectar número" }).click();
    await expect(dialogo.getByText("passam a ser enviados por e-mail")).toBeVisible();
    await dialogo.getByLabel("Sua senha").fill("senha-do-teste-123");
    await dialogo.getByLabel("Código do autenticador").fill("222222");
    await dialogo.getByRole("button", { name: "Desconectar número" }).click();
    await expect(avisoDeSucesso(page, "Número desconectado.")).toBeVisible();
    await expect(page.getByRole("button", { name: "Conectar número" })).toBeVisible();
  });

  test("pausa alterada em outra sessão: o diálogo não troca de ação e nada é aplicado", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    let pausa = { pausado: false, versao: 0 };
    const pedidos: { pausado: boolean; versao: number }[] = [];
    await page.route((u) => u.pathname === "/v1/plataforma/whatsapp-numeros", (r) => r.fulfill({ json: { ...numeros, pausa } }));
    await page.route((u) => u.pathname === "/v1/plataforma/whatsapp-pausa", (r) => {
      pedidos.push(r.request().postDataJSON() as { pausado: boolean; versao: number });
      return r.fulfill(respostaProblema(409, "A pausa foi alterada em outra sessão. Atualize a tela e tente novamente."));
    });
    await page.clock.install();
    await entrarNoConsole(page, email, segredo);
    await abrir(page);

    const chave = page.getByRole("switch", { name: "Pausar envios automáticos" });
    await chave.click();
    const dialogo = page.getByRole("dialog");
    await expect(dialogo.getByRole("heading", { name: "Pausar envios automáticos" })).toBeVisible();
    // outra sessão pausa e a carga automática traz a novidade com o diálogo aberto
    pausa = { pausado: true, versao: 1 };
    const carga = page.waitForResponse((r) => new URL(r.url()).pathname === "/v1/plataforma/whatsapp-numeros");
    await page.clock.fastForward("01:01");
    await carga;
    await expect(chave).toHaveAttribute("aria-checked", "true");
    await expect(dialogo.getByRole("heading", { name: "Pausar envios automáticos" })).toBeVisible();
    await dialogo.getByLabel(/Motivo/).fill("pausa pedida com a tela antiga");
    await dialogo.getByRole("button", { name: "Pausar envios" }).click();
    await expect(dialogo).toHaveCount(0);
    await expect(page.getByRole("alert")).toContainText("A pausa foi alterada em outra sessão. Nenhuma alteração foi aplicada.");
    expect(pedidos).toMatchObject([{ pausado: true, versao: 0 }]);
    await conferirLayout(page, info, "whatsapp-pausa-conflito");
  });

  test("o QR Code expirado sai da tela", async ({ page, request }, info) => {
    const { email, segredo } = await criarDono(page, request, info);
    await page.route((u) => u.pathname === "/v1/plataforma/whatsapp", (r) => r.fulfill({ json: { disponivel: true, provedor: "evolution", situacao: "desconectado", conectado: false } }));
    await page.route((u) => u.pathname === "/v1/plataforma/whatsapp/conectar", (r) => r.fulfill({ json: { situacao: "conectando", imagem: PNG, codigo: "" } }));
    await page.clock.install();
    await entrarNoConsole(page, email, segredo);
    await abrir(page);

    await page.getByRole("button", { name: "Conectar número" }).click();
    const dialogo = page.getByRole("dialog");
    await dialogo.getByLabel("Sua senha").fill("senha-do-teste-123");
    await dialogo.getByLabel("Código do autenticador").fill("111111");
    await dialogo.getByRole("button", { name: "Gerar QR Code" }).click();
    const qr = page.getByRole("img", { name: "QR Code para conectar o número do Nitrous" });
    await expect(qr).toBeVisible();
    await expect(page.getByText("O QR Code expira em 1 minuto.")).toBeVisible();
    await page.clock.fastForward("01:01");
    await expect(qr).toHaveCount(0);
    await expect(page.getByText("O QR Code expirou. Gere um novo para conectar.")).toBeVisible();
    await expect(page.getByRole("button", { name: "Gerar novo QR Code" })).toBeVisible();
  });
});
