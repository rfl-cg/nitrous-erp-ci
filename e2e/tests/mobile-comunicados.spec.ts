import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { expect, test } from "@playwright/test";

// LX-12: comunicados da equipe (publicar, card em destaque, sino, confirmar leitura, quem leu, arquivar) e consentimento do Web Push
// por aparelho e por categoria. Roda no computador e em todos os perfis de toque (mobile-*.spec.ts).
// O push do servidor é sempre o falso (NITROUS_PUSH_FALSO): nenhuma notificação real sai. O navegador é simulado por um script
// de início (service worker, PushManager e Notification), porque o Edge de teste não assina push de verdade.

/** Navegador com push simulado: a assinatura é guardada na sessão da aba e o pedido de permissão é sempre aceito. */
const NAVEGADOR_COM_PUSH = () => {
  const guardada = () => sessionStorage.getItem("push-e2e");
  const sub = () => {
    const endpoint = guardada();
    return endpoint
      ? { endpoint, toJSON: () => ({ endpoint, keys: { p256dh: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4", auth: "BTBZMqHH6r4Tts7J_aSIgg" } }), unsubscribe: async () => (sessionStorage.removeItem("push-e2e"), true) }
      : null;
  };
  const reg = {
    active: {},
    pushManager: {
      getSubscription: async () => sub(),
      subscribe: async () => {
        sessionStorage.setItem("push-e2e", "https://push.nitrous.test/e2e-" + Math.random().toString(36).slice(2));
        return sub();
      },
    },
  };
  Object.defineProperty(navigator, "serviceWorker", { configurable: true, value: { getRegistration: async () => reg, register: async () => reg, ready: Promise.resolve(reg), addEventListener() {} } });
  let permissao = "default";
  Object.defineProperty(window, "PushManager", { configurable: true, value: function PushManager() {} });
  Object.defineProperty(window, "Notification", {
    configurable: true,
    value: Object.assign(function Notification() {}, { requestPermission: async () => (permissao = "granted") }, {}),
  });
  Object.defineProperty(window.Notification, "permission", { configurable: true, get: () => permissao });
};

test("comunicados: publicar, card em destaque, sino, confirmar leitura, quem leu e arquivar", async ({ page, request, browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque } = perfil(info);
  const minimo = toque ? 44 : 0;
  const sufixo = `${Date.now().toString(36)}.${info.project.name}`;
  const emailAna = emailUnico("ana.com", info);
  const titulo = `Inventário sábado ${sufixo}`;

  const api = await empresaPorApi(request, { prefixo: "comunicados", empresa: "Comunicados E2E", nome: "Dono Comunicados" }, info);
  const emailAdmin = api.email;
  const lojas = await api.get("/lojas");
  const grupo = (await api.post("/grupos-acesso", { nome: "Equipe de loja", permissoes: ["agenda.ver"] })).id as string;
  await api.post("/funcionarios", {
    nome: "Ana da Loja",
    email: emailAna,
    lojas: [lojas[0].id],
    horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
    acesso: { permitir: true, grupo_id: grupo, senha: SENHA },
  });

  // ---- o gestor publica, para toda a equipe, pedindo confirmação, com um anexo ----
  await entrar(page, emailAdmin, { aguardarSaida: true });
  await page.goto("/comunicados");
  await expect(page.getByRole("heading", { level: 1, name: "Comunicados" })).toBeVisible();
  await expect(page.getByTestId("comunicados-recebidos").or(page.getByText("Nenhum comunicado"))).toBeVisible();
  await verificaLayout(page, { minimo });
  await page.getByTestId("comunicado-novo").click();
  await page.getByTestId("comunicado-titulo").fill(titulo);
  await page.getByTestId("comunicado-texto").fill("Todos na loja às 8h. Levem o coletor e a lista impressa.");
  await page.getByRole("switch", { name: "Exigir confirmação de leitura" }).click();
  await page.getByTestId("comunicado-arquivo").setInputFiles({ name: "escala.txt", mimeType: "text/plain", buffer: Buffer.from("segunda: Ana") });
  await page.getByTestId("comunicado-publicar").click();
  await expect(page.getByText("Comunicado enviado a 2 pessoas.")).toBeVisible();
  const gestao = page.getByTestId("comunicado-gestao").filter({ hasText: titulo });
  await expect(gestao).toBeVisible();
  await expect(gestao.getByTestId("comunicado-numeros")).toContainText("0 de 2 leram");
  await expect(gestao.getByTestId("comunicado-numeros")).toContainText("0 de 2 confirmaram");
  await expect(gestao.getByTestId("comunicado-anexo")).toContainText("escala.txt");
  await verificaLayout(page, { minimo });

  // ---- o gestor também recebeu: card no Início até confirmar ----
  await page.goto("/");
  const destaque = page.getByTestId("comunicados-destaque");
  await expect(destaque.getByTestId("comunicado-card").filter({ hasText: titulo })).toBeVisible();
  await verificaLayout(page, { minimo });
  await destaque.getByTestId("comunicado-confirmar").click();
  await expect(destaque).toHaveCount(0);

  // ---- Ana (outro navegador): selo no sino, aviso, card pendente, confirma ----
  const ctx = await contextoDoPerfil(browser, info);
  const ana = await ctx.newPage();
  try {
    await entrar(ana, emailAna, { aguardarSaida: true });
    await expect(ana.getByTestId("sino-selo")).toHaveText("1");
    await ana.getByTestId("sino").click();
    const painel = ana.getByTestId("sino-painel");
    await expect(painel.getByText(titulo)).toBeVisible();
    await painel.getByText(titulo).click();
    await expect(ana).toHaveURL(/\/comunicados/);
    const card = ana.getByTestId("comunicado-card").filter({ hasText: titulo });
    await expect(card).toHaveAttribute("data-pendente", "true");
    await expect(card.getByTestId("comunicado-anexo")).toContainText("escala.txt");
    await verificaLayout(ana, { minimo });
    await card.getByTestId("comunicado-confirmar").click();
    await expect(card).toHaveAttribute("data-pendente", "false");
    await expect(card.getByTestId("comunicado-confirmado")).toBeVisible();
    await ana.goto("/");
    await expect(ana.getByTestId("comunicados-destaque")).toHaveCount(0);
    await expect(ana.getByTestId("sino-selo")).toHaveCount(0);
  } finally {
    await ctx.close();
  }

  // ---- o gestor vê quem leu e confirmou, e arquiva ----
  await page.goto("/comunicados");
  await page.getByRole("tab", { name: "Publicados" }).click();
  const linha = page.getByTestId("comunicado-gestao").filter({ hasText: titulo });
  await expect(linha.getByTestId("comunicado-numeros")).toContainText("2 de 2 leram");
  await expect(linha.getByTestId("comunicado-numeros")).toContainText("2 de 2 confirmaram");
  await linha.getByTestId("comunicado-quem-leu").click();
  const leituras = linha.getByTestId("comunicado-leituras");
  await expect(leituras.getByText("Ana da Loja")).toBeVisible();
  await expect(leituras.getByText(/Confirmou em/)).toHaveCount(2);
  await linha.getByTestId("comunicado-arquivar").click();
  await page.getByRole("button", { name: "Arquivar", exact: true }).last().click();
  await expect(page.getByTestId("comunicado-gestao").filter({ hasText: titulo })).toHaveCount(0);
  await page.getByRole("tab", { name: "Arquivados" }).click();
  await expect(page.getByTestId("comunicado-gestao").filter({ hasText: titulo })).toBeVisible();
});

test("push: consentimento por aparelho e por categoria, e cancelamento ao sair da conta", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const { toque } = perfil(info);
  const minimo = toque ? 44 : 0;
  const api = await empresaPorApi(request, { prefixo: "push", empresa: "Push E2E", nome: "Dona Push" }, info);
  const email = api.email;
  const estado = (): Promise<{ ativo: boolean; aparelhos: { categorias: string[] }[] }> => api.get("/notificacoes/push");
  test.skip(!(await estado()).ativo, "o servidor da pilha não está com NITROUS_PUSH_FALSO (ou chaves VAPID)");

  await page.addInitScript(NAVEGADOR_COM_PUSH);
  await entrar(page, email, { aguardarSaida: true });
  await page.goto("/notificacoes/preferencias");
  const secao = page.getByTestId("push-secao");
  await expect(secao).toBeVisible();
  // nada é pedido sozinho: o aparelho começa desligado e sem categorias
  expect((await estado()).aparelhos).toHaveLength(0);
  await expect(secao.getByTestId("push-cat-comunicados")).toHaveCount(0);

  await secao.getByTestId("push-ativar").click();
  await expect(secao.getByTestId("push-desativar")).toBeVisible();
  let aparelhos = (await estado()).aparelhos;
  expect(aparelhos).toHaveLength(1);
  expect(aparelhos[0].categorias).toEqual([]); // ativar o aparelho não liga categoria nenhuma
  await verificaLayout(page, { minimo, formularios: true });

  // cada categoria é uma escolha
  const comunicados = secao.getByRole("switch", { name: "Push de Comunicados neste aparelho" });
  const vendas = secao.getByRole("switch", { name: "Push de Vendas neste aparelho" });
  await expect(comunicados).toHaveAttribute("aria-checked", "false");
  await comunicados.click();
  await expect(comunicados).toHaveAttribute("aria-checked", "true");
  await vendas.click();
  await expect(vendas).toHaveAttribute("aria-checked", "true");
  await expect.poll(async () => [...(await estado()).aparelhos[0].categorias].sort()).toEqual(["comunicados", "vendas"]);
  await vendas.click();
  await expect(vendas).toHaveAttribute("aria-checked", "false");
  await expect.poll(async () => (await estado()).aparelhos[0].categorias).toEqual(["comunicados"]);

  // desativar neste aparelho apaga a assinatura
  await secao.getByTestId("push-desativar").click();
  await expect(secao.getByTestId("push-ativar")).toBeVisible();
  expect((await estado()).aparelhos).toHaveLength(0);

  // sair da conta cancela o push do aparelho (o menu da conta é o do computador)
  await secao.getByTestId("push-ativar").click();
  await expect(secao.getByTestId("push-desativar")).toBeVisible();
  expect((await estado()).aparelhos).toHaveLength(1);
  if (!toque) {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("sair").click();
    await expect(page).toHaveURL(/\/login/);
    expect((await estado()).aparelhos).toHaveLength(0);
  }
});
