import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";

// IA-ESFORCO-62: o esforço do modelo nas configurações do Assistente e o «Pensando…» no chat. A API do E2E usa o provedor de IA falso
// (nada sai para a rede). Roda no computador e em todos os perfis de toque.

async function abrirAssistente(page: Page) {
  await page.getByTestId("assistente-ia").click();
  await expect(page.getByTestId("painel-ia")).toBeVisible();
}

async function abrirConfig(page: Page) {
  await abrirAssistente(page);
  await page.getByTestId("ia-config-abrir").click();
  const cfg = page.getByRole("dialog", { name: "Configurações do Assistente" });
  await expect(cfg.getByTestId("ia-esforco")).toBeVisible();
  return cfg;
}

async function conferir(page: Page, info: TestInfo, nome: string) {
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    if (perfil(info).toque) await verificaLayout(page, { formularios: true, navegacao: "[data-testid=ia-esforco] button", conteudo: "[data-testid=ia-config]" });
    await page.screenshot({ path: info.outputPath(`${nome}-${tema}.png`) });
  }
  await aplicarTema(page, "light");
}

async function perguntar(page: Page, texto: string) {
  const campo = page.getByRole("textbox", { name: "Mensagem para o Assistente" });
  await campo.fill(texto);
  await page.getByRole("button", { name: "Enviar", exact: true }).click();
}

/** Segura a resposta em fluxo até `soltar()`, para a tela ficar no «Pensando…» o tempo do teste. */
async function segurarFluxo(page: Page) {
  let soltar!: () => void;
  const espera = new Promise<void>((r) => (soltar = r));
  await page.route("**/v1/ia/conversar/stream", async (rota) => {
    await espera;
    await rota.continue().catch(() => undefined); // a pessoa já parou a resposta
  });
  return async () => {
    soltar();
    await page.unrouteAll({ behavior: "wait" });
  };
}

test("o esforço se escolhe, fica gravado e o chat mostra «Pensando…» com «Parar»", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "esforco.ia", empresa: "Esforco IA", nome: "Dona Esforco", base }, info);
  await entrar(page, api.email, { exato: true, titulo: "Dona" });

  // no «Padrão» (o de toda empresa) o chat segue como antes: sem fluxo e sem contador
  await abrirAssistente(page);
  const comum = page.waitForRequest((r) => /\/v1\/ia\/conversar$/.test(r.url()) && r.method() === "POST");
  await perguntar(page, "Qual foi o melhor mês?");
  await comum;
  await expect(page.getByTestId("ia-pensando-tempo")).toHaveCount(0);

  await page.getByTestId("ia-config-abrir").click();
  const cfg = page.getByRole("dialog", { name: "Configurações do Assistente" });
  const niveis = cfg.getByRole("radiogroup", { name: "Esforço da IA" });
  const opcao = (nome: string) => niveis.getByRole("radio", { name: nome, exact: true });
  await expect(opcao("Padrão")).toHaveAttribute("aria-checked", "true");
  for (const nome of ["Rápido", "Baixo", "Alto", "Máximo"]) await expect(opcao(nome)).toBeEnabled();
  await expect(cfg.getByTestId("ia-esforco-explica")).toHaveText("Do jeito que é hoje. Responde direto, como hoje, sem pensar antes.");
  await expect(cfg.getByTestId("ia-esforco-modelo")).toContainText("deepseek-flash");
  await conferir(page, info, "00-padrao");

  await opcao("Alto").click();
  await expect(opcao("Alto")).toHaveAttribute("aria-checked", "true");
  await expect(page.getByText("Esforço da IA: Alto. Vale a partir da próxima pergunta.")).toBeVisible();
  await expect(cfg.getByTestId("ia-esforco-explica")).toContainText("Pensa bastante");
  expect((await api.get("/ia/config")).esforco).toBe("alto");
  await conferir(page, info, "01-alto");

  // teclado: a seta só leva o foco (a escolha grava na hora); Enter escolhe
  await opcao("Alto").focus();
  await page.keyboard.press("ArrowRight");
  await expect(opcao("Máximo")).toBeFocused();
  await expect(opcao("Alto")).toHaveAttribute("aria-checked", "true");
  await page.keyboard.press("Enter");
  await expect(opcao("Máximo")).toHaveAttribute("aria-checked", "true");
  await expect.poll(async () => (await api.get("/ia/config")).esforco).toBe("maximo");

  await page.reload();
  const depois = await abrirConfig(page);
  await expect(depois.getByRole("radio", { name: "Máximo", exact: true })).toHaveAttribute("aria-checked", "true");
  await page.keyboard.press("Escape");
  await expect(depois).toBeHidden();

  // pensando: o tempo corre e dá para parar
  let soltar = await segurarFluxo(page);
  await perguntar(page, "Qual produto me deu mais lucro?");
  await expect(page.getByTestId("ia-status-ferramenta")).toHaveText("Pensando…");
  await expect(page.getByTestId("ia-pensando-tempo")).toHaveText(/^[1-9]\d*\ss$/);
  if (perfil(info).toque) await verificaLayout(page, { navegacao: "[data-testid=ia-parar]", conteudo: "[data-testid=painel-ia] .sh-body" });
  await page.screenshot({ path: info.outputPath("02-pensando.png") });
  await page.getByTestId("ia-parar").click();
  await expect(page.getByText("Resposta interrompida.")).toBeVisible();
  await soltar();

  // e, sem parar, a resposta chega
  const respostas = page.getByTestId("painel-ia").locator(".sh-body > .m.ia");
  const antes = await respostas.count();
  soltar = await segurarFluxo(page);
  await perguntar(page, "E o segundo?");
  await expect(page.getByTestId("ia-pensando-tempo")).toBeVisible();
  await soltar();
  await expect(page.getByTestId("ia-pensando-tempo")).toHaveCount(0);
  await expect(respostas).toHaveCount(antes + 1);
});

test("modelo que não deixa escolher: os níveis ficam desligados e a tela diz por quê", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "esforco.sem", empresa: "Esforco Sem", nome: "Dona Sem", base }, info);
  await entrar(page, api.email, { exato: true, titulo: "Dona" });
  const motivo = "Este modelo não deixa escolher o esforço. Quem troca o modelo é o administrador do sistema.";
  // o E2E tem um modelo só: a resposta real volta trocando apenas o que o servidor diria de um modelo sem o ajuste (a regra é do teste Go)
  await page.route("**/v1/ia/config", async (rota) => {
    const resposta = await rota.fetch();
    await rota.fulfill({ response: resposta, json: { ...(await resposta.json()), modelo_ia: { provedor: "deepseek", modelo: "modelo-sem-ajuste", aceitos: ["padrao"], motivo } } });
  });
  const cfg = await abrirConfig(page);
  await expect(cfg.getByRole("radio", { name: "Padrão", exact: true })).toHaveAttribute("aria-checked", "true");
  for (const nome of ["Rápido", "Baixo", "Alto", "Máximo"]) {
    const nivel = cfg.getByRole("radio", { name: nome, exact: true });
    await expect(nivel).toBeDisabled();
    await expect(nivel).toHaveAccessibleDescription(motivo); // o leitor de tela diz por que está desligado
  }
  await expect(cfg.getByTestId("ia-esforco-explica")).toHaveText(motivo);
  await expect(cfg.getByTestId("ia-esforco-modelo")).toContainText("modelo-sem-ajuste");
  await conferir(page, info, "03-sem-ajuste");
});

test("o nível mudou depois que o chat foi aberto: a pergunta vai pelo outro caminho, sem erro", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "esforco.velho", empresa: "Esforco Velho", nome: "Dona Velha", base }, info);
  const nivel = (esforco: string) => api.put("/ia/config", { ligada: true, teto_microusd: 5_000_000, reserva_resumo_microusd: 0, esforco });
  await nivel("alto");
  await entrar(page, api.email, { exato: true, titulo: "Dona" });
  const uso = page.waitForResponse((r) => /\/v1\/ia\/uso$/.test(r.url()));
  await abrirAssistente(page);
  await uso;
  await nivel("padrao"); // outra pessoa mudou: a tela ainda acha que o modelo pensa e pede o fluxo, que o servidor recusa
  const recusa = page.waitForResponse((r) => r.url().endsWith("/v1/ia/conversar/stream"));
  const inteira = page.waitForResponse((r) => /\/v1\/ia\/conversar$/.test(r.url()) && r.request().method() === "POST");
  const respostas = page.getByTestId("painel-ia").locator(".sh-body > .m.ia");
  const antes = await respostas.count();
  await perguntar(page, "Qual foi o melhor mês?");
  expect((await recusa).status()).toBe(409);
  expect((await inteira).status()).toBe(200);
  await expect(respostas).toHaveCount(antes + 1);
  await expect(page.getByTestId("painel-ia")).not.toContainText("tempo real não está ligada");
});

test("sem a permissão de configurar a IA não há engrenagem e o servidor recusa", async ({ page, request }, info) => {
  const api = await empresaPorApi(request, { prefixo: "esforco.perm", empresa: "Esforco Perm", nome: "Dona Perm", base }, info);
  const grupo = await api.post("/grupos-acesso", { nome: "Só conversa", permissoes: ["ia.usar"] });
  const lojas = await api.get("/lojas");
  const email = emailUnico("esforco.usa", info);
  await api.post("/funcionarios", { nome: "Rita Conversa", email, lojas: [lojas[0].id], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  await entrar(page, email, { exato: true, titulo: "Rita" });
  await abrirAssistente(page);
  await expect(page.getByRole("textbox", { name: "Mensagem para o Assistente" })).toBeEnabled();
  await expect(page.getByTestId("ia-config-abrir")).toHaveCount(0);
  const login = await request.post(`${base}/v1/auth/login`, { data: { email, senha: SENHA } });
  const r = await request.put(`${base}/v1/ia/config`, { headers: { Authorization: `Bearer ${(await login.json()).access_token}` }, data: { ligada: true, teto_microusd: 1_000_000, reserva_resumo_microusd: 0, esforco: "maximo" } });
  expect(r.status(), await r.text()).toBe(403);
  expect((await api.get("/ia/config")).esforco).toBe("padrao");
});
