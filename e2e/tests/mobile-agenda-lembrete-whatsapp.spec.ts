import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { cadastrarEmpresa, emailUnico, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// AG-13: o interruptor «Avisar também por WhatsApp» em Agenda › Configurações. Desligado por padrão; quando o aviso não chegaria, a
// tela diz por quê. Nada é enviado aqui. Roda no computador e em todos os perfis de toque (mobile-*.spec.ts).

test("agenda: ligar o lembrete por WhatsApp", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const email = emailUnico("agenda.zap", info);
  await cadastrarEmpresa(page, `Agenda Zap E2E ${info.project.name} ${Date.now().toString(36)}`, email, { nome: "Admin Agenda" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const ligado = async () => (await (await page.request.get("/v1/agenda/preferencias", { headers })).json()).lembrete_whatsapp;

  await page.goto("/agenda/configuracoes");
  const interruptor = page.getByRole("switch", { name: "Lembrete por WhatsApp" });
  await expect(interruptor).toHaveAttribute("aria-checked", "false");
  // empresa nova não tem canal de WhatsApp: a tela diz por que nada chegaria
  await expect(page.getByTestId("agenda-prefs-whatsapp-motivo")).toContainText("não tem o WhatsApp ativado");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo: toque ? 44 : 0 });
  await interruptor.click();
  await page.getByTestId("agenda-prefs-salvar").click();
  await expect.poll(ligado).toBe(true);
  await page.reload();
  await expect(interruptor).toHaveAttribute("aria-checked", "true");
});
