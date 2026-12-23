import { criarContaConfirmada } from "./helpers/confirmacao-email";
import { expect, test, type Page } from "@playwright/test";
import { passoDoAssistente } from "./helpers/campos";
import { verificaLayoutAssistente, aplicarTema } from "./helpers/layout";
import { destinatarioUnico, emailsPara, textoDoEmail } from "./helpers/mailpit";
import { SENHA, entrar } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// E-04: primeiro acesso (passo a passo de boas-vindas) e convite de usuário por e-mail.
// Roda no desktop e nos perfis de celular e tablet (specs `mobile-*`). Sem chamada externa: a consulta do CNPJ é simulada.
const CNPJ = "42407426000104";
const CONSULTA = {
  cnpj: CNPJ, razao_social: "Papelaria Aurora Comercio Ltda", nome_fantasia: "PAPELARIA AURORA", situacao: "ATIVA", cnae: "4761003", email: "contato@aurora.nitrous.test", telefone: "7133334444",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA" },
};

// Cada carregamento de rota protegida renova a sessão pelo cookie (/v1/auth/refresh, que gira o refresh token). Se
// outra navegação chegar antes dessa resposta, a renovação é cancelada: a API já girou o token, o navegador não recebe
// o cookie novo, e a próxima tentativa cai em 401 e manda para /login. Por isso espera a renovação de cada navegação.
async function navegar(p: Page, acao: () => Promise<unknown>) {
  const renovou = p.waitForResponse((r) => r.url().endsWith("/v1/auth/refresh") && r.request().method() === "POST");
  await acao();
  await renovou;
}

async function criarConta(p: Page, empresa: string, email: string) {
  // cadastro:ok o spec testa o passo a passo do primeiro acesso: o cadastrarEmpresa o dispensaria
  await p.goto("/cadastro");
  await p.getByLabel("Nome da empresa").fill(empresa);
  await p.getByLabel("Seu nome").fill("Dona " + empresa);
  await p.getByLabel("E-mail").fill(email);
  await p.getByLabel("Senha").fill(SENHA);
  await criarContaConfirmada(p);
  // o código do e-mail leva à nova configuração («Olá»). ONB-03: /primeiro-acesso redireciona para ela; o passo a passo antigo
  // (E-04) só abre com ?etapa=, para os convites e as notas, até as telas 8 e 9 entrarem na configuração nova
  await navegar(p, () => p.goto("/primeiro-acesso?etapa=empresa"));
}

const png = (p: Page) =>
  p.evaluate(() => {
    const c = document.createElement("canvas");
    c.width = 240;
    c.height = 100;
    const x = c.getContext("2d")!;
    x.fillStyle = "#146c50";
    x.fillRect(0, 0, 240, 100);
    return c.toDataURL().split(",")[1];
  });

test("primeiro acesso: 6 etapas, loja, logomarca, convite por e-mail e a senha pelo link", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByRole>) => (toque ? l.tap() : l.click());
  await p.route("**/v1/consultas/cnpj/*", (r) => r.fulfill({ json: CONSULTA }));
  const dona = `dona.${info.project.name}.${Date.now()}@nitrous.test`;
  const convidado = destinatarioUnico("convidado");
  const proximo = p.getByTestId("pa-proximo");
  const passo = passoDoAssistente(p);

  await criarConta(p, "Aurora E04", dona);
  await expect(p).toHaveURL(/\/primeiro-acesso\?etapa=empresa$/);
  await expect(passo).toHaveText("Etapa 1 de 6: Sua empresa");
  await expect(p.getByTestId("pa-empresa")).toHaveValue("Aurora E04");
  for (const tema of ["light", "dark"]) {
    await aplicarTema(p, tema);
    await verificaLayoutAssistente(p, toque);
  }

  // 1 · empresa: nome e CNPJ com a consulta preenchendo a razão social
  await p.getByTestId("pa-empresa").fill("Aurora Papelaria");
  await p.getByTestId("pa-cnpj").fill(CNPJ);
  await clicar(p.getByTestId("pa-buscar-cnpj"));
  await expect(p.getByTestId("pa-razao")).toHaveValue("Papelaria Aurora Comercio Ltda");
  await clicar(proximo);

  // 2 · loja: o nome e o endereço vêm da consulta e ficam nos dados fiscais da loja
  await expect(passo).toHaveText("Etapa 2 de 6: Sua loja");
  await expect(p.getByTestId("pa-loja")).toHaveValue("Papelaria Aurora");
  await expect(p.getByTestId("pa-numero")).toHaveValue("120");
  await p.getByTestId("pa-telefone").fill("7133334444");
  await verificaLayoutAssistente(p, toque);
  await clicar(proximo);

  // 3 · logomarca
  await expect(passo).toHaveText("Etapa 3 de 6: Logomarca");
  await expect(proximo).toHaveText(/Pular/);
  await p.getByTestId("pa-logo-arquivo").setInputFiles({ name: "marca.png", mimeType: "image/png", buffer: Buffer.from(await png(p), "base64") });
  await expect(p.getByTestId("pa-logo-img")).toBeVisible();
  await expect(proximo).toHaveText(/Próximo/);
  await verificaLayoutAssistente(p, toque);
  await clicar(proximo);

  // 4 · convidar usuários: dados incompletos mostram os erros do formulário; completo envia o convite
  await expect(passo).toHaveText("Etapa 4 de 6: Convidar usuários");
  await expect(proximo).toHaveText(/Pular/);
  await p.getByTestId("pa-conv-nome").fill("Beatriz Convidada");
  await clicar(p.getByTestId("pa-conv-enviar"));
  await expect(p.getByText("Informe um e-mail válido.")).toBeVisible();
  await expect(p.getByText("Escolha o grupo de acesso.")).toBeVisible();
  await p.getByTestId("pa-conv-email").fill(convidado);
  await p.getByTestId("pa-conv-grupo").selectOption({ label: "Vendedor" });
  await verificaLayoutAssistente(p, toque);
  await clicar(p.getByTestId("pa-conv-enviar"));
  await expect(p.getByTestId("pa-convidados")).toContainText("Beatriz Convidada");
  await expect(p.getByTestId("pa-convidados")).toContainText("Convite enviado");
  await expect(p.getByTestId("pa-conv-outro")).toBeVisible(); // "adicionar outro" volta ao formulário
  await clicar(p.getByTestId("pa-conv-outro"));
  await expect(p.getByTestId("pa-conv-nome")).toHaveValue("");
  await clicar(proximo);

  // 5 · fiscal: opcional; "Depois" segue sem abrir a configuração
  await expect(passo).toHaveText("Etapa 5 de 6: Notas fiscais");
  await expect(proximo).toHaveText(/Depois/);
  await verificaLayoutAssistente(p, toque);
  await clicar(proximo);

  // 6 · pronto: o resumo mostra o que foi feito
  await expect(passo).toHaveText("Etapa 6 de 6: Pronto");
  const resumo = p.getByTestId("pa-resumo");
  await expect(resumo).toContainText("Aurora Papelaria");
  await expect(resumo).toContainText("Papelaria Aurora");
  await expect(resumo).toContainText("Beatriz Convidada");
  await expect(resumo).toContainText("Enviada");
  await verificaLayoutAssistente(p, toque);
  await clicar(p.getByTestId("salvar"));
  await expect(p).toHaveURL(/\/$/);
  await expect(p.getByRole("heading", { level: 1 })).toContainText("Dona");

  // gravado de verdade: empresa, loja, logomarca e usuário convidado
  const login = await p.request.post("/v1/auth/login", { data: { email: dona, senha: SENHA } });
  const headers = { Authorization: `Bearer ${(await login.json()).access_token}` };
  const me = await (await p.request.get("/v1/auth/me", { headers })).json();
  expect(me.empresa).toBe("Aurora Papelaria");
  expect(me.primeiro_acesso).toBe(false);
  expect(me.loja_atual.nome).toBe("Papelaria Aurora");
  const dados = await (await p.request.get(`/v1/lojas/${me.loja_atual.id}/empresa`, { headers })).json();
  expect(dados).toMatchObject({ cnpj: CNPJ, razao_social: "Papelaria Aurora Comercio Ltda", cidade: "Salvador", uf: "BA", numero: "120", telefone: "7133334444" });
  expect((await (await p.request.get(`/v1/lojas/${me.loja_atual.id}/logo`, { headers })).json()).imagem).toBeTruthy();
  const equipe = await (await p.request.get("/v1/funcionarios?q=Beatriz", { headers })).json();
  expect(equipe.items.map((f: { email: string }) => f.email)).toContain(convidado);

  // nunca reabre sozinho
  await p.reload();
  await expect(p).toHaveURL(/\/$/);
  await expect(p.getByRole("heading", { level: 1 })).toContainText("Dona");

  // o e-mail do convite chega ao Mailpit com o link de uso único; a pessoa define a senha e entra
  let corpo = "";
  await expect
    .poll(async () => {
      const msgs = await emailsPara(p.request, convidado);
      if (!msgs.length) return 0;
      corpo = await textoDoEmail(p.request, msgs[0].ID);
      return msgs.length;
    }, { timeout: 20_000 })
    .toBe(1);
  expect(corpo).toContain("Aurora Papelaria");
  const link = /(\/redefinir-senha\?token=[\w-]+&convite=1)/.exec(corpo);
  expect(link, corpo).not.toBeNull();
  const ctx2 = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const q = await ctx2.newPage();
  await q.goto(link![1]);
  await expect(q.getByRole("heading", { name: "Defina a sua senha" })).toBeVisible();
  await q.getByLabel(/^Senha/).fill("minha-senha-nova-123");
  await q.getByLabel("Repita a senha").fill("minha-senha-nova-123");
  await q.getByRole("button", { name: "Definir senha" }).click();
  await expect(q.getByRole("heading", { name: "Senha definida" })).toBeVisible();
  await entrar(q, convidado, { senha: "minha-senha-nova-123" });

  // ONB-03 (§3): quem entrou por convite passa pelo fluxo curto antes do Início
  const tocar = (l: ReturnType<typeof q.getByTestId>) => (toque ? l.tap() : l.click());
  const titulo = (nome: RegExp) => q.getByRole("heading", { level: 1, name: nome });
  const confere = () => verificaLayoutAssistente(q, toque, { raiz: ".cfg", geral: false });
  await expect(q).toHaveURL(/\/configurar/);
  await expect(titulo(/^Olá, Beatriz! Dona chamou você para Aurora Papelaria\./)).toBeVisible();
  await expect(q.getByTestId("cfg-convite-passos").locator('[data-linha="senha"]')).toContainText("Feito");
  await confere();
  await tocar(q.getByTestId("cfg-continuar"));
  await expect(titulo(/^Uma foto sua\?/)).toBeVisible();
  await expect(q.getByTestId("cfg-rotulo")).toContainText("2 de 5");
  await q.getByTestId("cfg-foto-arquivo").setInputFiles({ name: "eu.png", mimeType: "image/png", buffer: Buffer.from(await png(q), "base64") });
  await expect(q.getByTestId("cfg-foto-img")).toBeVisible();
  await confere();
  await tocar(q.getByTestId("cfg-continuar"));
  await expect(titulo(/^Proteja sua conta/)).toBeVisible();
  await expect(q.getByTestId("cfg-protecao")).toBeVisible();
  await confere();
  await tocar(q.getByTestId("cfg-continuar"));
  await expect(titulo(/^O Nitrous no seu bolso/)).toBeVisible();
  await confere();
  await tocar(q.getByTestId("cfg-continuar"));
  await expect(titulo(/^Quatro coisas/)).toBeVisible();
  for (let i = 0; i < 3; i++) await tocar(q.getByTestId("cfg-continuar")); // «Próxima»
  await expect(q.getByTestId("cfg-continuar")).toHaveText("Entendi");
  await confere();
  await tocar(q.getByTestId("cfg-continuar"));
  await expect(titulo(/^Tudo pronto, Beatriz!/)).toBeVisible();
  await confere();
  await tocar(q.getByTestId("cfg-inicio"));

  if (toque) {
    // VC-02: o grupo Vendedor abre direto no Modo vendedor (/campo) no celular e no tablet
    await expect(q).toHaveURL(/\/campo$/);
    await expect(q.getByRole("heading", { level: 1 })).toHaveText("Catálogo");
  } else {
    await expect(q.getByRole("heading", { level: 1 })).toContainText("Beatriz");
    await expect(q).toHaveURL(/\/$/);
  }
  await expect(passoDoAssistente(q)).toHaveCount(0); // o convidado nunca vê o assistente
  // o link vale uma vez só
  await q.goto(link![1]);
  await q.getByLabel(/^Senha/).fill("outra-senha-nova-456");
  await q.getByLabel("Repita a senha").fill("outra-senha-nova-456");
  await q.getByRole("button", { name: "Definir senha" }).click();
  await expect(q.getByText("Este link expirou ou já foi usado.")).toBeVisible();
  await ctx2.close();
  await ctx.close();
});

test("primeiro acesso: \"Fazer depois\" não reabre sozinho e dá para reabrir em Configurações", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByRole>) => (toque ? l.tap() : l.click());
  await criarConta(p, "Depois E04", `depois.${info.project.name}.${Date.now()}@nitrous.test`);
  await expect(p).toHaveURL(/\/primeiro-acesso\?etapa=empresa$/);

  // o X pede confirmação ("Fazer depois"); cancelar mantém o passo a passo
  await clicar(p.getByRole("button", { name: "Fechar" }));
  await clicar(p.getByRole("button", { name: "Cancelar" }));
  await expect(passoDoAssistente(p)).toHaveText("Etapa 1 de 6: Sua empresa");
  await clicar(p.getByTestId("pa-depois"));
  await expect(p).toHaveURL(/\/$/);
  await expect(p.getByRole("heading", { level: 1 })).toContainText("Dona");

  await navegar(p, () => p.reload());
  await expect(p).toHaveURL(/\/$/);
  await expect(p.getByRole("heading", { level: 1 })).toContainText("Dona");
  await navegar(p, () => p.goto("/cadastros/funcionarios"));
  await expect(p.getByRole("heading", { level: 1, name: "Funcionários" })).toBeVisible();
  await navegar(p, () => p.goto("/"));
  await expect(p).toHaveURL(/\/$/);
  await expect(p.getByRole("heading", { level: 1 })).toContainText("Dona");

  // reabre em Configurações e fecha de novo sem efeito colateral
  await navegar(p, () => p.goto("/configuracoes"));
  await expect(p.getByRole("link", { name: /Primeiro acesso/ })).toBeVisible();
  // ONB-03 (§8): o mesmo rótulo, no mesmo lugar, abre a configuração nova
  await clicar(p.getByRole("link", { name: /Primeiro acesso/ }));
  await expect(p).toHaveURL(/\/configurar/);
  await expect(p.getByTestId("configurar")).toBeVisible();
  await navegar(p, () => p.goto("/configurar?passo=cnpj"));
  await expect(p.getByTestId("cfg-empresa")).toHaveValue("Depois E04");
  await navegar(p, () => p.goto("/configurar?passo=retomar"));
  await clicar(p.getByTestId("cfg-agora-nao"));
  await expect(p).toHaveURL(/\/$/);
  // o endereço antigo leva à configuração nova
  await navegar(p, () => p.goto("/primeiro-acesso"));
  await expect(p).toHaveURL(/\/configurar/);
  await ctx.close();
});
