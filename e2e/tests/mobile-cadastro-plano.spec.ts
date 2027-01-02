import { expect, test, type APIRequestContext, type APIResponse, type Page, type TestInfo } from "@playwright/test";
import { apiUrl } from "./api-url";
import { codigoDoDono, criarDono } from "./helpers/console";
import { SENHA } from "./helpers/empresa";
import { respostaProblema } from "./helpers/falhar-rota";
import { aplicarTema, semRolagemLateral, TEMAS, verificaLayout } from "./helpers/layout";

// SAAS-04: cadastro em etapas com plano. Os estados são SIMULADOS por `page.route`. Só o último teste ativa a escolha de plano no
// servidor, pela API do dono, e desativa no fim: cada rodada roda com um worker e o seu próprio servidor, um teste de cada vez.

const catalogo = {
  teste_dias: 14,
  planos: [
    { codigo: "essencial", nome: "Essencial", descricao: "Para começar.", preco_mensal: "99.90", preco_anual: "999.00", max_usuarios: 3, max_lojas: 1, servicos: [], destaque: true },
    { codigo: "pro", nome: "Pro", descricao: "Para crescer.", preco_mensal: "249.00", servicos: ["fiscal"], destaque: false },
  ],
  servicos: [
    { codigo: "fiscal", nome: "Fiscal", descricao: "NF-e, NFC-e e NFS-e.", preco_mensal: "49.01", depende: [] },
    { codigo: "contabilidade_sped", nome: "Contabilidade e SPED", descricao: "Arquivos fiscais.", preco_mensal: "69.00", depende: ["fiscal"] },
    { codigo: "marketing", nome: "Marketing", descricao: "Campanhas.", depende: [] },
  ],
};

async function ligarNaTela(page: Page) {
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill({ json: { cadastro_aberto: true, escolha_de_plano: true } }));
  await page.route("**/v1/auth/planos", (r) => r.fulfill({ json: catalogo }));
}

async function preencherAcesso(page: Page) {
  await expect(page.getByRole("heading", { name: "Dados de acesso" })).toBeVisible();
  await page.getByLabel("Seu nome").fill("Admin");
  await page.getByLabel("E-mail").fill("plano@nitrous.test");
  await page.getByLabel("Senha").fill("senha-forte-123");
  await page.getByRole("button", { name: "Continuar" }).click();
}

async function ateOPlano(page: Page) {
  await preencherAcesso(page);
  await page.getByLabel("Nome da empresa").fill("Loja do Plano");
  await page.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByRole("heading", { name: "Seleção do plano" })).toBeVisible();
}

test("etapas, plano, serviços com dependência, resumo e o que vai no cadastro", async ({ page }) => {
  await ligarNaTela(page);
  const enviados: { corpo: Record<string, unknown>; chave: string | undefined }[] = [];
  await page.route("**/v1/auth/cadastro**", (r) => {
    enviados.push({ corpo: r.request().postDataJSON() as Record<string, unknown>, chave: r.request().headers()["idempotency-key"] });
    return r.fulfill(respostaProblema(422, "Invalid", { detail: "Teste", errors: [{ location: "body.plano", message: "Este plano não está mais disponível. Selecione outro." }] }));
  });
  await page.goto("/cadastro");
  await ateOPlano(page);

  const resumo = page.getByTestId("resumo-assinatura");
  await expect(page.getByRole("radio", { name: /^Essencial/ })).toBeChecked();
  await expect(page.getByText("Indicado", { exact: true })).toBeVisible();
  await page.getByRole("checkbox", { name: /^Contabilidade e SPED/ }).check();
  const fiscal = page.getByRole("checkbox", { name: /^Fiscal/ });
  await expect(fiscal).toBeChecked();
  await expect(fiscal).toBeDisabled();
  await expect(resumo).toContainText("R$ 217,91 por mês");

  await page.getByRole("radio", { name: "Anual", exact: true }).check();
  await expect(resumo).toContainText("R$ 999,00 por ano + R$ 118,01 por mês");
  await page.getByRole("radio", { name: /^Pro/ }).check();
  await expect(resumo).toContainText("Preço não definido");
  await expect(resumo.getByText("Total", { exact: true })).toHaveCount(0);
  await expect(page.getByRole("checkbox", { name: /^Fiscal/ })).toBeDisabled();
  await page.getByRole("radio", { name: "Mensal", exact: true }).check();
  await expect(resumo).toContainText("R$ 318,00 por mês");
  await verificaLayout(page);

  await page.getByRole("button", { name: "Iniciar teste de 14 dias" }).click();
  await expect.poll(() => enviados.length).toBe(1);
  expect(enviados[0].corpo).toMatchObject({ empresa: "Loja do Plano", nome: "Admin", email: "plano@nitrous.test", plano: "pro", ciclo: "mensal", servicos: ["contabilidade_sped"] });
  expect(enviados[0].corpo).not.toHaveProperty("preco");
  expect(enviados[0].chave?.length).toBeGreaterThanOrEqual(16);
  await expect(page.getByRole("radio", { name: /^Essencial/ })).toBeFocused(); // o foco vai ao campo com erro
  // o plano saiu do catálogo entre a tela e o envio: a pessoa seleciona novamente, sem troca automática
  await expect(page.getByText("Este plano não está mais disponível. Selecione outro.")).toBeVisible();
  await expect(page.getByRole("radio", { name: /^Pro/ })).not.toBeChecked();
  await expect(page.getByRole("radio", { name: /^Essencial/ })).not.toBeChecked();
});

test("recarregar mantém o que foi digitado, menos a senha, e volta à etapa", async ({ page }) => {
  await ligarNaTela(page);
  await page.goto("/cadastro");
  await ateOPlano(page);
  await page.getByRole("radio", { name: /^Pro/ }).check();
  await page.reload();
  await expect(page.getByText("Informe a senha novamente para continuar o cadastro.")).toBeVisible();
  await expect(page.getByLabel("E-mail")).toHaveValue("plano@nitrous.test");
  await expect(page.getByLabel("Senha")).toHaveValue("");
  expect(await page.evaluate(() => JSON.stringify({ ...sessionStorage }))).not.toContain("senha-forte-123");
  await page.getByLabel("Senha").fill("senha-forte-123");
  await page.getByRole("button", { name: "Continuar" }).click();
  await expect(page.getByRole("radio", { name: /^Pro/ })).toBeChecked();
});

test("girar o aparelho e voltar uma etapa não perdem o que foi digitado", async ({ page }) => {
  await ligarNaTela(page);
  await page.goto("/cadastro");
  await ateOPlano(page);
  await page.getByRole("checkbox", { name: /^Marketing/ }).check();
  const antes = page.viewportSize()!;
  await page.setViewportSize({ width: antes.height, height: antes.width });
  await expect(page.getByRole("checkbox", { name: /^Marketing/ })).toBeChecked();
  await page.setViewportSize(antes);
  await page.getByRole("button", { name: "Voltar" }).click();
  await expect(page.getByLabel("Nome da empresa")).toHaveValue("Loja do Plano");
  await verificaLayout(page);
});

test("cupom do link sai do endereço; benefício e recusa aparecem na etapa do plano", async ({ page }) => {
  await ligarNaTela(page);
  let recusar = false;
  await page.route("**/v1/auth/cupom", (r) =>
    recusar
      ? r.fulfill(respostaProblema(422, "Invalid", { detail: "Teste", errors: [{ location: "body.cupom", message: "Cupom inválido ou indisponível." }] }))
      : r.fulfill({ json: { tipo: "teste_ampliado", descricao: "Período de teste de 60 dias" } }),
  );
  await page.goto("/cadastro#cupom=PARCEIRO60");
  await expect(page).toHaveURL(/\/cadastro$/);
  await ateOPlano(page);
  await expect(page.getByLabel("Cupom (opcional)")).toHaveValue("PARCEIRO60");
  let cadastros = 0;
  await page.route("**/v1/auth/cadastro**", (r) => {
    cadastros++;
    return r.abort();
  });
  await page.getByLabel("Cupom (opcional)").press("Enter"); // Enter aplica o cupom e não cria a empresa
  await expect(page.getByText("Período de teste de 60 dias")).toBeVisible();
  await expect(page.getByRole("button", { name: "Iniciar período de teste" })).toBeVisible();
  expect(cadastros).toBe(0);
  recusar = true;
  await page.getByRole("radio", { name: /^Pro/ }).check();
  await expect(page.getByText("Período de teste de 60 dias")).toHaveCount(0); // o benefício valia para o outro plano
  await page.getByRole("button", { name: "Aplicar cupom" }).click();
  await expect(page.getByText("Cupom inválido ou indisponível.")).toBeVisible();
  await expect(page.getByLabel("Cupom (opcional)")).toBeFocused();
  await verificaLayout(page);
});

test("sair do cadastro apaga o que foi digitado", async ({ page }) => {
  await ligarNaTela(page);
  await page.goto("/cadastro");
  await ateOPlano(page);
  await page.getByRole("link", { name: "Entrar" }).click();
  await expect(page.getByRole("heading", { name: "Entre na sua empresa" })).toBeVisible(); // a tela de cadastro já saiu
  await expect.poll(() => page.evaluate(() => sessionStorage.getItem("nitrous.cadastro-plano"))).toBeNull();
  await page.goto("/cadastro");
  await expect(page.getByRole("heading", { name: "Dados de acesso" })).toBeVisible();
  await expect(page.getByLabel("E-mail")).toHaveValue("");
});

test("rascunho com mais de uma hora não volta", async ({ page }) => {
  await ligarNaTela(page);
  await page.goto("/cadastro");
  await ateOPlano(page);
  await page.evaluate(() => {
    const r = JSON.parse(sessionStorage.getItem("nitrous.cadastro-plano")!) as { gravadoEm: number };
    sessionStorage.setItem("nitrous.cadastro-plano", JSON.stringify({ ...r, gravadoEm: r.gravadoEm - 61 * 60_000 }));
  });
  await page.reload();
  await expect(page.getByRole("heading", { name: "Dados de acesso" })).toBeVisible();
  await expect(page.getByLabel("E-mail")).toHaveValue("");
});

test("opções que não respondem não prendem o cadastro no indicador de carregamento", async ({ page }) => {
  await page.route("**/v1/auth/opcoes", () => {}); // pedido pendurado
  await page.goto("/cadastro");
  await expect(page.getByRole("button", { name: "Criar conta" })).toBeVisible({ timeout: 20_000 });
});

test("escolha desativada entre a tela e o envio avisa que o plano não foi registrado", async ({ page }, info) => {
  await ligarNaTela(page); // o servidor segue com a escolha desativada e ignora o plano enviado
  await page.goto("/cadastro");
  await expect(page.getByRole("heading", { name: "Dados de acesso" })).toBeVisible();
  await page.getByLabel("Seu nome").fill("Admin");
  await page.getByLabel("E-mail").fill(`desativada-${info.project.name}-${Date.now()}@nitrous.test`);
  await page.getByLabel("Senha").fill("senha-forte-123");
  await page.getByRole("button", { name: "Continuar" }).click();
  await page.getByLabel("Nome da empresa").fill("Loja Desativada");
  await page.getByRole("button", { name: "Continuar" }).click();
  await page.getByRole("button", { name: "Iniciar teste de 14 dias" }).click();
  const aviso = page.getByText("A conta foi criada sem o plano selecionado.");
  await expect(aviso).toBeVisible();
  await expect(page).not.toHaveURL(/\/cadastro/);
  // o aviso longo não some em poucos segundos: o relógio dele é de meio minuto, e há como fechar
  const duracao = await page.locator(".toast", { has: aviso }).locator(".toast-pavio").evaluate((e) => e.getAnimations()[0]?.effect?.getTiming().duration);
  expect(duracao).toBe(30_000);
  await page.getByRole("button", { name: "Fechar", exact: true }).click();
  await expect(aviso).toBeHidden();
});

test("sem as opções, a conta não é criada sem aviso; quando voltam com seleção de plano, ela é pedida", async ({ page }) => {
  let falhar = true;
  let cadastros = 0;
  await page.route("**/v1/auth/opcoes", (r) =>
    r.fulfill(falhar ? respostaProblema(500, "Erro", { detail: "Falha" }) : { json: { cadastro_aberto: true, escolha_de_plano: true } }),
  );
  await page.route("**/v1/auth/planos", (r) => r.fulfill({ json: catalogo }));
  await page.route("**/v1/auth/cadastro**", (r) => {
    cadastros++;
    return r.abort();
  });
  await page.goto("/cadastro#cupom=PARCEIRO60");
  await page.getByLabel("Nome da empresa").fill("Loja sem Opções");
  await page.getByLabel("Seu nome").fill("Admin");
  await page.getByLabel("E-mail").fill("opcoes@nitrous.test");
  await page.getByLabel("Senha").fill("senha-forte-123");
  await page.getByRole("button", { name: "Criar conta" }).click();
  await expect(page.getByText("A conta não foi criada: as opções de cadastro não foram carregadas.")).toBeVisible();
  falhar = false;
  await page.getByRole("button", { name: "Criar conta" }).click();
  await expect(page.getByRole("heading", { name: "Dados de acesso" })).toBeVisible();
  await expect(page.getByText("A conta ainda não foi criada.")).toBeVisible();
  await expect(page.getByLabel("E-mail")).toHaveValue("opcoes@nitrous.test");
  expect(cadastros).toBe(0);
});

test("catálogo vazio avisa que o cupom não foi aplicado", async ({ page }) => {
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill({ json: { cadastro_aberto: true, escolha_de_plano: true } }));
  await page.route("**/v1/auth/planos", (r) => r.fulfill({ json: { teste_dias: 14, planos: [], servicos: [] } }));
  await page.goto("/cadastro#cupom=PARCEIRO60");
  await ateOPlano(page);
  await expect(page.getByText("O cupom PARCEIRO60 não foi aplicado.")).toBeVisible();
});

test("escolha desativada com a tela aberta volta ao cadastro comum com o que foi digitado", async ({ page }) => {
  let ligada = true;
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill({ json: { cadastro_aberto: true, escolha_de_plano: ligada } }));
  await page.route("**/v1/auth/planos", (r) =>
    r.fulfill(ligada ? respostaProblema(500, "Erro", { detail: "Falha" }) : respostaProblema(404, "Não encontrado", { detail: "Desativada" })),
  );
  await page.goto("/cadastro");
  await ateOPlano(page);
  ligada = false;
  await page.getByRole("button", { name: "Tentar novamente" }).click();
  await expect(page.getByRole("button", { name: "Criar conta" })).toBeVisible();
  await expect(page.getByLabel("Nome da empresa")).toHaveValue("Loja do Plano");
  await expect(page.getByLabel("E-mail")).toHaveValue("plano@nitrous.test");
  await expect(page.getByRole("list", { name: "Etapas do cadastro" })).toHaveCount(0);
});

test("planos que não carregam oferecem nova tentativa; sem as opções, vale o formulário de sempre", async ({ page }) => {
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill({ json: { cadastro_aberto: true, escolha_de_plano: true } }));
  let falhar = true;
  await page.route("**/v1/auth/planos", (r) => (falhar ? r.fulfill(respostaProblema(500, "Erro", { detail: "Falha" })) : r.fulfill({ json: catalogo })));
  await page.goto("/cadastro");
  await ateOPlano(page);
  await expect(page.getByText("Não foi possível carregar os planos")).toBeVisible();
  await expect(page.getByRole("button", { name: "Iniciar teste" })).toBeDisabled();
  falhar = false;
  await page.getByRole("button", { name: "Tentar novamente" }).click();
  await expect(page.getByRole("radio", { name: /^Essencial/ })).toBeChecked();

  await page.unroute("**/v1/auth/opcoes");
  await page.route("**/v1/auth/opcoes", (r) => r.fulfill(respostaProblema(500, "Erro", { detail: "Falha" })));
  await page.goto("/cadastro");
  await expect(page.getByRole("button", { name: "Criar conta" })).toBeVisible();
});

test("com a escolha desligada, o cadastro é o de sempre", async ({ page }, info) => {
  await page.goto("/cadastro");
  await expect(page.getByRole("button", { name: "Criar conta" })).toBeVisible();
  await expect(page.getByRole("list", { name: "Etapas do cadastro" })).toHaveCount(0);
  await page.getByLabel("Nome da empresa").fill("Loja sem Plano");
  await page.getByLabel("Seu nome").fill("Admin");
  await page.getByLabel("E-mail").fill(`semplano-${info.project.name}-${Date.now()}@nitrous.test`);
  await page.getByLabel("Senha").fill("senha-forte-123");
  await page.getByRole("button", { name: "Criar conta" }).click();
  await expect(page).not.toHaveURL(/\/cadastro/);
});

/** Token do dono da plataforma (senha e código do autenticador), pela API. */
async function tokenDoDono(page: Page, request: APIRequestContext, info: TestInfo) {
  const API = await apiUrl(request);
  const dono = await criarDono(page, request, info);
  const login = await request.post(API + "/v1/auth/login?modo=token", { data: { email: dono.email, senha: SENHA } });
  expect(login.ok(), await login.text()).toBeTruthy();
  const desafio = (await login.json()).verificacao.desafio as string;
  const r = await request.post(API + "/v1/auth/2fa/verificar?modo=token", { data: { desafio, codigo: await codigoDoDono(page, dono.segredo) } });
  expect(r.ok(), await r.text()).toBeTruthy();
  return { API, headers: { Authorization: `Bearer ${(await r.json()).access_token as string}` } };
}

/** Capturas para conferência (o E2E focado publica `test-results/telas`): 1366, 820 e 390 px, claro e escuro, e texto a 200%. */
async function fotografarEtapa(page: Page) {
  const antes = page.viewportSize()!;
  for (const [largura, altura] of [[1366, 768], [820, 1180], [390, 844]]) {
    await page.setViewportSize({ width: largura, height: altura });
    for (const tema of TEMAS) {
      await aplicarTema(page, tema);
      await page.screenshot({ path: `test-results/telas/saas04-plano-${largura}-${tema}.png`, fullPage: true });
    }
  }
  const estilo = await page.addStyleTag({ content: "html { font-size: 200% !important; }" });
  await semRolagemLateral(page, { referencia: "janela", tolerancia: 2, mensagem: "etapa do plano a 200%" });
  await page.screenshot({ path: "test-results/telas/saas04-plano-390-texto200.png", fullPage: true });
  await estilo.evaluate((e) => (e as HTMLElement).remove());
  await aplicarTema(page, "light");
  await page.setViewportSize(antes);
}

test("escolha ativada no servidor: etapas até criar a empresa", async ({ page, request, hasTouch }, info) => {
  test.slow(); // o código do autenticador pode esperar a próxima janela
  const { API, headers } = await tokenDoDono(page, request, info);
  const motivo = "Teste de ponta a ponta do cadastro";
  const codigo = `e2ecad_${info.project.name.replaceAll("-", "_")}`;
  const nome = `Teste ${info.project.name}`;
  const conferir = async (resposta: Promise<APIResponse>) => {
    const r = await resposta;
    expect(r.ok(), await r.text()).toBeTruthy();
  };
  const console_ = API + "/v1/plataforma/";
  const ativar = (ligado: boolean) => conferir(request.put(console_ + "cadastro-planos", { headers, data: { ligado, motivo } }));
  const plano = { nome, ativo: true, motivo, comercial: { preco_mensal: "99,90", visivel_cadastro: true, destaque: false, todos_servicos: true } };
  await conferir(request.put(console_ + "planos/" + codigo, { headers, data: plano }));
  try {
    await ativar(true);
    const email = `complano-${info.project.name}-${Date.now()}@nitrous.test`;
    const preencher = async () => {
      await expect(page.getByRole("heading", { name: "Dados de acesso" })).toBeVisible();
      await page.getByLabel("Seu nome").fill("Admin");
      await page.getByLabel("E-mail").fill(email);
      await page.getByLabel("Senha").fill(SENHA);
      await page.getByRole("button", { name: "Continuar" }).click();
      await page.getByLabel("Nome da empresa").fill("Loja com Plano");
      await page.getByRole("button", { name: "Continuar" }).click();
      await page.getByRole("radio", { name: new RegExp(`^${nome}\\b`) }).check();
    };
    await page.goto("/cadastro");
    await preencher();

    // Enter no cupom não cria a empresa
    await page.getByLabel("Cupom (opcional)").fill("NAOEXISTE");
    await page.getByLabel("Cupom (opcional)").press("Enter");
    await expect(page.getByText("Cupom inválido ou indisponível.")).toBeVisible();
    await expect(page).toHaveURL(/\/cadastro$/);
    await page.getByLabel("Cupom (opcional)").fill("");

    // sair apaga o rascunho; recarregar mantém
    await page.getByRole("link", { name: "Entrar" }).click();
    await expect(page.getByRole("heading", { name: "Entre na sua empresa" })).toBeVisible();
    await page.goto("/cadastro");
    await expect(page.getByLabel("E-mail")).toHaveValue("");
    await preencher();
    await page.reload();
    await expect(page.getByLabel("E-mail")).toHaveValue(email);
    await page.getByLabel("Senha").fill(SENHA);
    await page.getByRole("button", { name: "Continuar" }).click();
    await expect(page.getByRole("radio", { name: new RegExp(`^${nome}\\b`) })).toBeChecked();
    await verificaLayout(page);
    if (!hasTouch) await fotografarEtapa(page);

    // a resposta do primeiro envio se perde depois de o servidor criar a conta; o reenvio não pode avisar que o plano faltou
    await page.route(
      "**/v1/auth/cadastro**",
      async (r) => {
        const criada = await r.fetch();
        expect(criada.ok(), await criada.text()).toBeTruthy();
        await r.abort("failed");
      },
      { times: 1 },
    );
    const iniciar = page.getByRole("button", { name: /^Iniciar teste de \d+ dias?$/ });
    await iniciar.click();
    await expect(page.getByText("Não foi possível concluir agora. Tente novamente.")).toBeVisible();
    await iniciar.click();
    await expect(page).not.toHaveURL(/\/cadastro/);
    // contagem única, sem nova tentativa: o aviso seria emitido antes da troca de tela, e esperar ele sumir esconderia a falha
    expect(await page.getByText(/A seleção de plano foi desativada/).count()).toBe(0);
    expect(await page.evaluate(() => sessionStorage.getItem("nitrous.cadastro-plano"))).toBeNull();
  } finally {
    await ativar(false);
    await conferir(request.post(console_ + "planos/" + codigo + "/arquivar", { headers, data: { motivo } }));
  }
});
