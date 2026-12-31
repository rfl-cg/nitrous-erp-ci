import { provarPergunta } from "./helpers/acesso";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral, semEstouroEmTodas } from "./helpers/layout";
import { proximoCodigoTOTP } from "./helpers/totp";
import { TEMPO } from "./helpers/tempos";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { abrirContaNoToque } from "./helpers/navegacao";

// S-09: alertas de segurança. Senhas erradas na API geram o alerta; a lista mostra, a configuração desliga um tipo e a escolha volta do servidor.
// Roda no computador e nos perfis de toque (o nome mobile-*.spec.ts liga os três).

test("segurança: alerta de senhas erradas na lista e configuração salva", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "seguranca", empresa: "Segurança E2E", nome: "Operador Segurança", base }, info);

  // cinco senhas erradas seguidas da mesma conta: o alerta nasce uma vez só
  for (let i = 0; i < 6; i++) {
    const x = await request.post(base + "/v1/auth/login", { data: { email, senha: "senha-errada-xyz" } });
    expect(x.status()).toBe(401);
  }

  await entrar(page, email, { exato: true, titulo: "Operador" });

  await page.goto("/configuracoes/seguranca");
  await expect(page.getByRole("heading", { level: 1, name: "Segurança" })).toBeVisible();
  const linha = page.getByTestId("seg-linha").filter({ hasText: "Senhas incorretas na conta de Operador Segurança" });
  await expect(async () => {
    await page.reload();
    await expect(linha).toHaveCount(1, { timeout: 3000 });
  }).toPass({ timeout: 20_000 });
  await expect(linha).toContainText("Alta");
  await expect(linha).not.toContainText("senha-errada-xyz");
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });

  // configuração: desliga um tipo, salva e a escolha volta ao recarregar
  await page.getByRole("tab", { name: "Destinatários e tipos de alerta" }).click();
  const chaves = page.getByRole("switch", { name: /Receber: Chave de API criada/ });
  await expect(chaves).toHaveAttribute("aria-checked", "true");
  await chaves.click();
  await page.getByTestId("seg-salvar").click();
  await expect(page.getByText("Configuração de segurança salva.")).toBeVisible();
  await page.reload();
  await expect(page.getByRole("switch", { name: /Receber: Chave de API criada/ })).toHaveAttribute("aria-checked", "false");
  await expect(page.getByRole("switch", { name: /Receber: Tentativas com senha incorreta/ })).toHaveAttribute("aria-checked", "true");
  // sem rolagem lateral
  await semRolagemLateral(page);
});

// PERM-27: a trilha de acesso da empresa e «meu histórico de acesso». Mudar a guarda grava uma linha de política; a verificação confere a cadeia.
test("segurança: trilha de acesso mostra a mudança, verifica a cadeia e há histórico próprio", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "trilha", empresa: "Trilha E2E", nome: "Auditor Trilha", base }, info);
  await entrar(page, email, { exato: true, titulo: "Auditor" });
  await page.goto("/configuracoes/seguranca?aba=trilha");
  await expect(page.getByTestId("trilha-acesso")).toBeVisible();
  await page.getByRole("spinbutton", { name: "Meses de retenção" }).or(page.getByLabel("Meses de retenção")).fill("24");
  await page.getByTestId("trilha-guardar").click();
  await expect(page.getByText("Retenção da trilha salva.")).toBeVisible();
  const linha = page.getByTestId("trilha-linha").filter({ hasText: "Alterou a política de acesso" });
  await expect(async () => {
    await page.getByRole("combobox", { name: "Evento" }).selectOption("politica");
    await expect(linha.first()).toBeVisible({ timeout: 3000 });
  }).toPass({ timeout: 20_000 });
  await expect(linha.first()).toContainText("Retenção da trilha alterada");
  await semEstouroEmTodas(page, { larguras: perfil(info).larguras });
  await page.getByTestId("trilha-verificar").click();
  await expect(page.getByTestId("trilha-resultado")).toContainText("Íntegra");
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });
  await semRolagemLateral(page);
  // cada pessoa vê o próprio histórico junto das sessões
  await page.goto("/configuracoes/seguranca?aba=sessoes");
  await expect(page.getByTestId("meu-historico-acesso")).toBeVisible();
  await semRolagemLateral(page);
});

// PERM-26: o dono vê o cartão do acesso de emergência, sem a verificação em duas etapas a tela explica o porquê e nada liga; a aba Emergências
// guarda a configuração. (O fluxo completo com o código do aplicativo, a faixa vermelha, o fim e a revisão está em mobile-duas-etapas.spec.ts e nos testes Go TestAcessoPERM26*.)
test("segurança: emergência pede o aplicativo e a aba guarda a configuração", async ({ page, request }, info) => {
  const { email, get } = await empresaPorApi(request, { prefixo: "emerg", empresa: "Emergência E2E", nome: "Dono Emergência", base }, info);
  await entrar(page, email, { exato: true, titulo: "Dono" });
  await page.goto("/configuracoes/seguranca?aba=emergencia");
  await expect(page.getByTestId("emergencias")).toBeVisible();
  await expect(page.getByText("Nenhuma emergência")).toBeVisible();
  const cartao = page.getByTestId("emergencia-cartao");
  await expect(cartao).toBeVisible();
  await expect(page.getByTestId("emergencia-iniciar")).toBeDisabled();
  await page.getByTestId("emergencia-motivo").fill("O gerente está sem celular e a política travou as vendas");
  await page.getByTestId("emergencia-codigo").fill("123456");
  await page.getByTestId("emergencia-iniciar").click();
  await expect(cartao.getByRole("alert")).toContainText(/duas etapas/i);
  await expect(page.getByTestId("faixa-emergencia")).toHaveCount(0);
  await page.getByLabel("Duração em minutos").fill("30");
  await provarPergunta(page, () => page.getByTestId("emergencia-salvar-config").click(), "Alterar emergência", () => get("/acesso/emergencia/config"));
  await expect(page.getByText("Configuração da emergência salva.")).toBeVisible();
  await page.reload();
  await expect(page.getByLabel("Duração em minutos")).toHaveValue("30");
  await semEstouroEmTodas(page, { larguras: perfil(info).larguras });
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });
  await semRolagemLateral(page);
});

test("segurança: detecção vem desligada e conserva os limites ao desligar", async ({ page, request }, info) => {
  const { email } = await empresaPorApi(request, { prefixo: "anomalias", empresa: "Anomalias E2E", nome: "Auditor Anomalias", base }, info);
  await entrar(page, email, { exato: true, titulo: "Auditor" });
  await page.goto("/configuracoes/seguranca?aba=configuracao");
  const ativa = page.getByRole("switch", { name: "Detectar comportamento fora do padrão" });
  const limite = page.getByLabel("Acessos recusados em 10 minutos");
  const salvar = page.getByRole("button", { name: "Salvar detecção" });
  await expect(ativa).toHaveAttribute("aria-checked", "false");
  await expect(limite).toHaveCount(0);
  await ativa.click();
  await expect(limite).toHaveValue("30");
  // PERM-41: os dois limites de IA nascem no padrão do §21
  await expect(page.getByLabel("Ferramentas de IA recusadas em 30 minutos")).toHaveValue("10");
  await expect(page.getByLabel("Limite diário de gasto de IA sem aviso (micro-dólares)")).toHaveValue("500000");
  // ANOM-01: os limites das aprovações e das delegações nascem no padrão do §21 e são salvos como os outros
  await expect(page.getByLabel("Decisões no dia antes de avaliar o ritmo")).toHaveValue("20");
  await expect(page.getByLabel("Segundos entre decisões (mediana)")).toHaveValue("5");
  await expect(page.getByLabel("Aprovações cruzadas no mês, em cada sentido")).toHaveValue("3");
  const delegantes = page.getByLabel("Pessoas delegando à mesma pessoa");
  await expect(delegantes).toHaveValue("3");
  await delegantes.fill("4");
  await limite.fill("42");
  await semEstouroEmTodas(page, { larguras: perfil(info).larguras });
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });
  await salvar.click();
  await expect(page.getByText("Detecção de anomalias salva.")).toBeVisible();
  await page.reload();
  await expect(limite).toHaveValue("42");
  await expect(delegantes).toHaveValue("4");
  await ativa.click();
  await salvar.click();
  await expect(page.getByText("Detecção de anomalias salva.")).toBeVisible();
  await page.reload();
  await expect(ativa).toHaveAttribute("aria-checked", "false");
  await ativa.click();
  await expect(limite).toHaveValue("42");
});

// PERM-28b: com o aplicativo autenticador ligado, o dono entra em emergência com o código dele, vê a faixa e encerra.
test("segurança: emergência com o código do aplicativo abre a faixa e encerra", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { email } = await empresaPorApi(request, { prefixo: "emergapp", empresa: "Emergência App", nome: "Dono Codigo", base }, info);
  await entrar(page, email, { exato: true, titulo: "Dono" });
  if (!perfil(info).toque) {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("duas-etapas").click();
  } else {
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-duas-etapas").click();
  }
  await page.getByTestId("dfa-ligar").click();
  const modal = page.getByRole("dialog", { name: "Ativar a verificação em duas etapas" });
  const chave = (await modal.getByTestId("dfa-chave").innerText()).replace(/\s/g, "");
  await modal.getByTestId("dfa-continuar").click();
  await modal.getByTestId("dfa-codigo").fill(await proximoCodigoTOTP(page, chave));
  await modal.getByTestId("dfa-guardei").check();
  await modal.getByTestId("dfa-concluir").click();
  await expect(page.getByText("Verificação em duas etapas ativada")).toBeVisible();

  await page.goto("/configuracoes/seguranca?aba=emergencia");
  await page.getByTestId("emergencia-motivo").fill("O gerente está sem celular e a política travou as vendas");
  await page.getByTestId("emergencia-codigo").fill(await proximoCodigoTOTP(page, chave));
  await page.getByTestId("emergencia-iniciar").click();
  const faixa = page.getByTestId("faixa-emergencia");
  await expect(faixa).toContainText("Acesso de emergência");
  await semRolagemLateral(page);
  await faixa.getByRole("button", { name: "Encerrar agora" }).click();
  await expect(faixa).toHaveCount(0);
});
