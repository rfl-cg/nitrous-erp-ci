import { expect, test } from "@playwright/test";
import { semRolagemLateral, verificaLayout } from "./helpers/layout";
import { contextoDoPerfil, perfil } from "./helpers/perfil";
import { cadastrarEmpresa, entrar, SENHA } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { empresaPorApi } from "./helpers/api-empresa";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { abrirContaNoToque } from "./helpers/navegacao";

// IA-01 / IA-00: o Assistente propõe e só o clique confirma; o teto diário vale. A API do E2E usa o provedor FALSO (NITROUS_AI_FAKE):
// nunca fala com a DeepSeek. Roda no desktop e em todos os perfis de toque.
const semAlvoDeToque = { navegacao: ".nao-existe-no-desktop" };

test("o Assistente propõe um cadastro, o cartão edita, cancela e confirma; o teto do dia bloqueia", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const projeto = testInfo.project;
  const toque = !!projeto.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const sufixo = `${projeto.name}.${Date.now()}`;
  const email = `ia01.${sufixo}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa IA01", email, { nome: "Admin IA01" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const achar = async (nome: string) => {
    const r = await page.request.get("/v1/clientes", { headers: h, params: { q: nome } });
    return ((await r.json()).items ?? []).filter((c: { nome: string }) => c.nome === nome);
  };

  const botao = page.getByTestId("assistente-ia");
  await expect(botao).toBeVisible();
  await expect(page.getByTestId("assistente-ia-ponto")).toHaveCount(0);
  await botao.click();
  const painel = page.getByTestId("painel-ia");
  await expect(painel).toBeVisible();
  await expect(painel.getByLabel("Gasto de IA hoje")).toContainText("IA hoje");
  await expect(painel.getByText("Confirma antes de agir")).toBeVisible();

  // pede um cadastro: vira cartão, e NADA é gravado antes do clique
  const nome = `Cliente IA ${sufixo}`;
  const campo = painel.getByLabel("Mensagem para o Assistente");
  await campo.fill(`Cadastre o cliente chamado ${nome}`);
  await painel.getByRole("button", { name: "Enviar" }).click();
  const cartao = painel.getByTestId("ia-cartao").first();
  await expect(cartao).toBeVisible();
  await expect(cartao).toHaveAttribute("data-estado", "proposta");
  await expect(cartao.getByText("Criar cliente").first()).toBeVisible();
  await expect(cartao.getByText("Aguardando confirmação")).toBeVisible();
  await expect(cartao.getByText(nome)).toBeVisible();
  expect(await achar(nome)).toHaveLength(0);
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);

  // Editar: o cartão muda sem voltar ao modelo
  await cartao.getByRole("button", { name: "Editar" }).click();
  await cartao.getByLabel("Nome", { exact: true }).fill(nome + " editado");
  await cartao.getByRole("button", { name: "Salvar edição" }).click();
  await expect(cartao.getByText(nome + " editado")).toBeVisible();
  expect(await achar(nome + " editado")).toHaveLength(0);

  // Confirmar: executa pelo mesmo service da tela
  await cartao.getByRole("button", { name: "Confirmar" }).click();
  await expect(cartao).toHaveAttribute("data-estado", "confirmada");
  await expect(cartao.getByText("Concluído", { exact: true })).toBeVisible();
  expect(await achar(nome + " editado")).toHaveLength(1);

  // Cancelar: nada é gravado
  const nome2 = `Cliente IA cancelado ${sufixo}`;
  await campo.fill(`Cadastre o cliente chamado ${nome2}`);
  await painel.getByRole("button", { name: "Enviar" }).click();
  const cartao2 = painel.getByTestId("ia-cartao").nth(1);
  await expect(cartao2).toHaveAttribute("data-estado", "proposta");
  // IA-V2-02: a conversa que continua reaproveita o cache de prompt, e a taxa de acerto aparece junto do gasto
  await expect(painel.getByTestId("ia-cache")).toHaveText(/Cache de prompt hoje\s*[1-9]\d*% da entrada/);
  await expect(page.getByTestId("assistente-ia-ponto")).toBeVisible(); // há ação esperando
  await cartao2.getByRole("button", { name: "Cancelar" }).click();
  await expect(cartao2).toHaveAttribute("data-estado", "cancelada");
  await expect(cartao2.getByText("Cancelado. Nada foi salvo.")).toBeVisible();
  expect(await achar(nome2)).toHaveLength(0);

  // o Sino e o Assistente são exclusivos
  // (no celular o Assistente é tela cheia e cobre o cabeçalho, então o toque no Sino não chega a ele: dispara o clique direto no Sino)
  if (await page.getByTestId("painel-ia").getAttribute("data-cheia") === "1") await page.getByTestId("sino").dispatchEvent("click");
  else await page.getByTestId("sino").click({ force: toque });
  await expect(page.getByTestId("painel-ia")).toHaveCount(0);

  if (!toque) {
    // Ctrl J abre e fecha; a busca Ctrl K leva a frase ao Assistente
    await page.keyboard.press("Escape");
    await page.keyboard.press("Control+j");
    await expect(page.getByTestId("painel-ia")).toBeVisible();
    await page.keyboard.press("Control+j");
    await expect(page.getByTestId("painel-ia")).toHaveCount(0);
    // a ajuda também é exclusiva com o Assistente
    await page.getByRole("button", { name: "Ajuda", exact: true }).click();
    await page.keyboard.press("Control+j");
    await expect(page.getByTestId("painel-ia")).toBeVisible();
    await expect(page.getByRole("complementary", { name: "Ajuda" })).toBeHidden();
    await page.keyboard.press("Control+j");
    const nome3 = `Cliente IA busca ${sufixo}`;
    await page.keyboard.press("Control+k");
    await page.getByRole("textbox", { name: "Busca global" }).fill(`Cadastre o cliente chamado ${nome3}`);
    await page.getByText(/^Pedir ao Assistente: /).click();
    await expect(page.getByTestId("ia-cartao").first()).toContainText(nome3);
    await page.getByTestId("ia-cartao").first().getByRole("button", { name: "Cancelar" }).click();
  }

  // teto do dia: com o teto zerado o Assistente explica; os comandos simples seguem (CO-01) e Enviar espera texto
  const teto = await page.request.put("/v1/ia/config", { headers: h, data: { ligada: true, teto_microusd: 0, reserva_resumo_microusd: 0 } });
  expect(teto.ok(), await teto.text()).toBeTruthy();
  await page.reload();
  await page.getByTestId("assistente-ia").click();
  const painel2 = page.getByTestId("painel-ia");
  await expect(painel2.getByText(/O teto de IA de hoje foi atingido/)).toBeVisible();
  await expect(painel2.getByText(/Os comandos simples continuam disponíveis/)).toBeVisible();
  await expect(painel2.getByLabel("Mensagem para o Assistente")).toBeEnabled();
  await expect(painel2.getByRole("button", { name: "Enviar" })).toBeDisabled();
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);
  await context.close();
});

// IA-V2-05: com o recurso «stream» ligado, o texto aparece aos poucos, dá para parar no meio e a resposta completa chega igual. Provedor FALSO.
test("a resposta do Assistente chega em tempo real e pode ser interrompida", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const email = `iav205.${testInfo.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa IA V205", email, { nome: "Admin IA V205" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  expect((await page.request.put("/v1/ia/recursos", { headers: h, data: { ligados: ["stream"] } })).ok()).toBeTruthy();

  await page.getByTestId("assistente-ia").click();
  const painel = page.getByTestId("painel-ia");
  const campo = painel.getByLabel("Mensagem para o Assistente");

  // o texto cresce aos poucos e o botão «Parar» fica à mão; parar mantém o que já chegou
  await campo.fill("Me dê um texto longo");
  await painel.getByRole("button", { name: "Enviar" }).click();
  const parcial = painel.getByTestId("ia-parcial");
  await expect(parcial).toContainText("palavraaa");
  await expect(parcial).not.toContainText("palavrach");
  const parar = painel.getByTestId("ia-parar");
  await expect(parar).toBeVisible();
  const caixa = await parar.boundingBox();
  if (toque && caixa) expect(Math.min(caixa.width, caixa.height)).toBeGreaterThanOrEqual(43);
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);
  await parar.click();
  await expect(painel.getByText("(resposta interrompida)")).toBeVisible();
  await expect(painel.getByTestId("ia-parcial")).toHaveCount(0);

  // sem parar: a resposta inteira chega e fica na conversa
  await campo.fill("Outro texto longo");
  await painel.getByRole("button", { name: "Enviar" }).click();
  await expect(painel.getByText("palavrach")).toBeVisible({ timeout: 20_000 });
  await expect(painel.getByTestId("ia-parcial")).toHaveCount(0);
});

// IA-V2-08: joinha por resposta: votar, trocar o voto e ver o total em «Configurações do Assistente». Provedor FALSO.
test("a pessoa avalia a resposta do Assistente e a empresa vê o total", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const email = `iav208.${testInfo.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa IA V208", email, { nome: "Admin IA V208" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  expect((await page.request.put("/v1/ia/recursos", { headers: h, data: { ligados: ["joinha"] } })).ok()).toBeTruthy();

  await page.getByTestId("assistente-ia").click();
  const painel = page.getByTestId("painel-ia");
  await painel.getByLabel("Mensagem para o Assistente").fill("Me dê um texto longo");
  await painel.getByRole("button", { name: "Enviar" }).click();
  const joinha = painel.getByTestId("ia-joinha");
  await expect(joinha).toBeVisible();
  for (const id of ["ia-joinha-sim", "ia-joinha-nao"]) {
    const caixa = await joinha.getByTestId(id).boundingBox();
    if (toque && caixa) expect(Math.min(caixa.width, caixa.height)).toBeGreaterThanOrEqual(43);
  }
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);

  // não ajudou, com motivo; depois muda de ideia
  await joinha.getByTestId("ia-joinha-nao").click();
  await expect(joinha.getByTestId("ia-joinha-nao")).toHaveAttribute("aria-pressed", "true");
  await joinha.getByTestId("ia-joinha-motivo").fill("Muito longo");
  await joinha.getByTestId("ia-joinha-enviar").click();
  await expect(joinha.getByTestId("ia-joinha-ok")).toBeVisible();
  await joinha.getByTestId("ia-joinha-sim").click();
  await expect(joinha.getByTestId("ia-joinha-sim")).toHaveAttribute("aria-pressed", "true");
  await expect(joinha.getByTestId("ia-joinha-nao")).toHaveAttribute("aria-pressed", "false");

  // o total aparece nas configurações (quem tem config.ia)
  await expect.poll(async () => (await (await page.request.get("/v1/ia/joinha/resumo", { headers: h })).json()).positivos).toBe(1);
  await painel.getByTestId("ia-config-abrir").click();
  await expect(page.getByTestId("ia-joinha-totais")).toHaveText(/1 avaliações positivas · 0 avaliações negativas/);
});

// IA-V2-06: a resposta traz um chip por registro citado e o chip abre o registro. Provedor FALSO («fonte do cliente <nome>» consulta e cita).
test("a resposta do Assistente traz o chip do registro e ele abre o cadastro", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const sufixo = `${testInfo.project.name}.${Date.now()}`;
  const email = `iav206.${sufixo}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa IA V206", email, { nome: "Admin IA V206" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const nome = `Cliente Fonte ${sufixo.replace(/[^a-z]/gi, "")}`;
  const cria = await page.request.post("/v1/clientes", { headers: h, data: { tipo_pessoa: "PF", nome } });
  expect(cria.ok()).toBeTruthy();
  expect((await page.request.put("/v1/ia/recursos", { headers: h, data: { ligados: ["fontes"] } })).ok()).toBeTruthy();

  await page.getByTestId("assistente-ia").click();
  const painel = page.getByTestId("painel-ia");
  await painel.getByLabel("Mensagem para o Assistente").fill(`Qual a fonte do cliente ${nome}`);
  await painel.getByRole("button", { name: "Enviar" }).click();
  const chip = painel.getByTestId("ia-fonte");
  await expect(chip).toHaveCount(1);
  await expect(chip).toContainText(nome);
  await expect(painel).not.toContainText("[[fonte");
  const caixa = await chip.boundingBox();
  if (toque && caixa) expect(caixa.height).toBeGreaterThanOrEqual(43);
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);
  await chip.click();
  await expect(page).toHaveURL(/\/cadastros\/clientes\/[0-9a-f-]{36}/);
});

// IA-V2-07: as sugestões aparecem depois da resposta e o toque envia a pergunta. Provedor FALSO («com sugestoes»).
test("o Assistente sugere a próxima pergunta e o toque a envia", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const email = `iav207.${testInfo.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa IA V207", email, { nome: "Admin IA V207" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  expect((await page.request.put("/v1/ia/recursos", { headers: h, data: { ligados: ["sugestoes"] } })).ok()).toBeTruthy();

  await page.getByTestId("assistente-ia").click();
  const painel = page.getByTestId("painel-ia");
  await painel.getByLabel("Mensagem para o Assistente").fill("Responda com sugestoes");
  await painel.getByRole("button", { name: "Enviar" }).click();
  const sugestoes = painel.getByTestId("ia-sugestao");
  await expect(sugestoes).toHaveCount(3);
  await expect(painel).not.toContainText("[[sugestao");
  const caixa = await sugestoes.first().boundingBox();
  if (toque && caixa) expect(caixa.height).toBeGreaterThanOrEqual(43);
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);
  const proxima = page.waitForResponse((r) => r.request().method() === "POST" && r.url().endsWith("/v1/ia/conversar") && r.ok());
  await sugestoes.first().click();
  await proxima; // o toque enviou a pergunta (o corpo vai por um Request do fetch, que o Playwright não expõe)
  await expect(painel.getByText("Quais contas vencem esta semana?").first()).toBeVisible();
  await expect(painel.getByText("Entendi o seu pedido").first()).toBeVisible(); // o provedor falso respondeu à pergunta tocada
});

// IA-V2-09: o Assistente propõe uma lembrança, a pessoa guarda com um toque, vê em Minha conta e apaga. Provedor FALSO («com memoria»).
test("a preferência proposta pelo Assistente é guardada, vista em Minha conta e apagada", async ({ browser }, testInfo) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!testInfo.project.use.hasTouch;
  const context = await contextoDoPerfil(browser, testInfo, { desktop: true });
  const page = await context.newPage();
  const email = `iav209.${testInfo.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Empresa IA V209", email, { nome: "Admin IA V209" });
  const login = await page.request.post("/v1/auth/login", { data: { email, senha: SENHA } });
  const h = { Authorization: `Bearer ${(await login.json()).access_token}` };
  expect((await page.request.put("/v1/ia/recursos", { headers: h, data: { ligados: ["memoria"] } })).ok()).toBeTruthy();

  await page.getByTestId("assistente-ia").click();
  const painel = page.getByTestId("painel-ia");
  await painel.getByLabel("Mensagem para o Assistente").fill("Responda com memoria");
  await painel.getByRole("button", { name: "Enviar" }).click();
  const proposta = painel.getByTestId("ia-lembrar");
  await expect(proposta).toContainText("Prefere ver os números por loja");
  await expect(painel).not.toContainText("[[memoria");
  const botao = proposta.getByTestId("ia-lembrar-guardar").first();
  const caixa = await botao.boundingBox();
  if (toque && caixa) expect(caixa.height).toBeGreaterThanOrEqual(43);
  await verificaLayout(page, toque ? undefined : semAlvoDeToque);
  await botao.click();
  await expect(proposta.getByTestId("ia-lembrar-ok")).toHaveCount(1);
  await page.keyboard.press("Escape"); // fecha o painel

  // Minha conta › Celular e códigos
  if (!toque) {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("celular").click();
  } else {
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-celular").click();
  }
  const modal = page.getByRole("dialog", { name: "Celular e códigos" });
  const cartao = modal.getByTestId("memoria-cartao");
  await expect(cartao.getByTestId("memoria-item")).toHaveCount(1);
  await expect(cartao).toContainText("Prefere ver os números por loja");
  await cartao.getByTestId("memoria-texto").fill("Meu fornecedor principal é a Distribuidora Aurora");
  await cartao.getByTestId("memoria-guardar").click();
  await expect(cartao.getByTestId("memoria-item")).toHaveCount(2);
  if (toque) await verificaLayout(page, { formularios: true, conteudo: ".modal" });
  await cartao.getByTestId("memoria-apagar").first().click();
  await expect(cartao.getByTestId("memoria-item")).toHaveCount(1);
  await expect(cartao).not.toContainText("Prefere ver os números por loja");
  const lista = await (await page.request.get("/v1/ia/memoria", { headers: h })).json();
  expect(lista.itens).toHaveLength(1);
});

// PERM-39/40: Minha conta › IA mostra o uso, a origem dos tetos e a retenção efetiva do histórico (90 dias sem perfil), sem rolagem lateral.
test("Minha conta › IA: uso pessoal e retenção do histórico", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = perfil(info).toque;
  const api = await empresaPorApi(request, { prefixo: "minha.ia", empresa: "Minha IA E2E", nome: "Admin Minha IA" }, info);
  await entrar(page, api.email, { titulo: "Admin" });
  await fazerDepois(page);
  if (!toque) {
    await page.getByTestId("menu-conta").click();
    await page.getByTestId("minha-ia-abrir").click();
  } else {
    await abrirContaNoToque(page);
    await page.getByTestId("gaveta-minha-ia").click();
  }
  const modal = page.getByTestId("minha-ia");
  await expect(modal.getByTestId("retencao-ia")).toContainText("Suas conversas ficam armazenadas por 90 dias.");
  await expect(modal).toContainText("Conversas no mês");
  await semRolagemLateral(page);
});
