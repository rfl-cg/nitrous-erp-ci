import { criarContaConfirmada } from "./helpers/confirmacao-email";
import { expect, test, type Page } from "@playwright/test";
import { verificaLayoutAssistente, aplicarTema } from "./helpers/layout";
import { destinatarioUnico, emailsPara, textoDoEmail } from "./helpers/mailpit";
import { SENHA, entrar } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { ehCelular } from "./helpers/navegacao";

// E-04 e ONB-01 a ONB-03: primeiro acesso (hoje «Configurar o Nitrous») e convite de usuário por e-mail.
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
  // o código do e-mail leva à configuração («Olá»)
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

test("primeiro acesso: empresa, loja, logomarca, convite por e-mail e a senha pelo link", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByRole>) => (toque ? l.tap() : l.click());
  await p.route("**/v1/consultas/cnpj/*", (r) => r.fulfill({ json: CONSULTA }));
  const dona = `dona.${info.project.name}.${Date.now()}@nitrous.test`;
  const convidado = destinatarioUnico("convidado");
  const seguir = p.getByTestId("cfg-continuar");
  const pular = p.getByTestId("cfg-pular");
  const tituloDe = (nome: string | RegExp) => p.getByRole("heading", { level: 1, name: nome });
  const conferir = () => verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });

  await criarConta(p, "Aurora E04", dona);
  await expect(p).toHaveURL(/\/configurar/);
  await clicar(seguir); // «Olá»
  await expect(p.getByTestId("cfg-empresa")).toHaveValue("Aurora E04");
  for (const tema of ["light", "dark"]) {
    await aplicarTema(p, tema);
    await conferir();
  }
  await aplicarTema(p, "light");

  // empresa e loja: nome e CNPJ, com a consulta preenchendo a razão social e o endereço, que ficam nos dados fiscais da loja
  await p.getByTestId("cfg-empresa").fill("Aurora Papelaria");
  await p.getByTestId("cfg-cnpj").fill(CNPJ);
  await clicar(p.getByTestId("cfg-buscar-cnpj"));
  await expect(p.getByTestId("cfg-auto-0")).toHaveText("Papelaria Aurora Comercio Ltda");
  await clicar(p.getByTestId("cfg-corrigir"));
  await expect(p.getByLabel("Número", { exact: true })).toHaveValue("120");
  await p.getByTestId("cfg-telefone").fill("7133334444");
  await conferir();
  await clicar(seguir);
  await clicar(p.getByTestId("cfg-seg-varejo"));
  await clicar(seguir);
  await expect(p.getByTestId("cfg-loja-principal")).toContainText("Papelaria Aurora");
  await conferir();
  await clicar(seguir);

  // logomarca
  await expect(tituloDe("Identidade da empresa")).toBeVisible();
  await p.getByTestId("cfg-logo-arquivo").setInputFiles({ name: "marca.png", mimeType: "image/png", buffer: Buffer.from(await png(p), "base64") });
  await expect(p.getByTestId("cfg-logo-img")).toBeVisible();
  await conferir();
  await clicar(seguir);

  // dados e recebimento ficam para depois; as notas são opcionais: «Ainda não emito» segue sem abrir a configuração fiscal
  await expect(tituloDe("Importar seus dados")).toBeVisible();
  await clicar(pular);
  await expect(tituloDe("Formas de recebimento")).toBeVisible();
  await clicar(pular);
  await expect(tituloDe("Emissão de notas fiscais")).toBeVisible();
  await conferir();
  await clicar(p.getByTestId("cfg-pular-passo"));

  // convidar usuários: dados incompletos mostram os erros do formulário; completo envia o convite e limpa o formulário
  await expect(tituloDe("Equipe da empresa")).toBeVisible();
  await expect(p).toHaveURL(/\/configurar\?passo=equipe/);
  await p.getByTestId("cfg-conv-nome").fill("Beatriz Convidada");
  await clicar(p.getByTestId("cfg-conv-enviar"));
  await expect(p.getByText("Informe um e-mail válido.")).toBeVisible();
  await expect(p.getByText("Selecione o grupo de acesso.")).toBeVisible();
  await p.getByTestId("cfg-conv-email").fill(convidado);
  await p.getByTestId("cfg-conv-grupo").selectOption({ label: "Vendedor" });
  await conferir();
  await clicar(p.getByTestId("cfg-conv-enviar"));
  await expect(p.getByTestId("cfg-enviados")).toContainText("Beatriz Convidada");
  await expect(p.getByTestId("cfg-enviados")).toContainText(convidado);
  await expect(p.getByTestId("cfg-enviados")).toContainText("Vendedor");
  await expect(p.getByTestId("cfg-conv-nome")).toHaveValue("");
  await clicar(seguir);

  // conectar, proteger, no bolso e tour ficam para depois
  for (const nome of ["Conectar seus canais", "Proteja sua conta", "O Nitrous no seu bolso", "Quatro recursos essenciais"]) {
    await expect(tituloDe(nome)).toBeVisible();
    await clicar(pular);
  }

  // pronto: o resumo mostra o que foi feito e o que ficou
  await expect(tituloDe("Configuração concluída, Dona!")).toBeVisible();
  const resumo = p.getByTestId("cfg-resumo");
  for (const id of ["cnpj", "lojas", "marca", "equipe"]) await expect(resumo.locator(`[data-passo="${id}"]`)).toContainText("Concluído");
  await expect(p.getByTestId("cfg-sum-depois").locator('[data-passo="notas"]')).toBeVisible();
  await conferir();
  await clicar(p.getByTestId("cfg-inicio"));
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
  await q.getByLabel("Confirme a senha").fill("minha-senha-nova-123");
  await q.getByRole("button", { name: "Definir senha" }).click();
  await expect(q.getByRole("heading", { name: "Senha definida" })).toBeVisible();
  await entrar(q, convidado, { senha: "minha-senha-nova-123" });

  // ONB-03 (§3): quem entrou por convite passa pelo fluxo curto antes do Início
  const tocar = (l: ReturnType<typeof q.getByTestId>) => (toque ? l.tap() : l.click());
  const titulo = (nome: RegExp) => q.getByRole("heading", { level: 1, name: nome });
  const confere = () => verificaLayoutAssistente(q, toque, { raiz: ".cfg", geral: false });
  await expect(q).toHaveURL(/\/configurar/);
  await expect(titulo(/^Olá, Beatriz! Dona convidou você para Aurora Papelaria\./)).toBeVisible();
  await expect(q.getByTestId("cfg-convite-passos").locator('[data-linha="senha"]')).toContainText("Concluído");
  await confere();
  await tocar(q.getByTestId("cfg-continuar"));
  await expect(titulo(/^Sua foto de perfil/)).toBeVisible();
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
  await expect(titulo(/^Quatro recursos essenciais/)).toBeVisible();
  for (let i = 0; i < 3; i++) await tocar(q.getByTestId("cfg-continuar")); // «Próxima»
  await expect(q.getByTestId("cfg-continuar")).toHaveText("Entendi");
  await confere();
  await tocar(q.getByTestId("cfg-continuar"));
  await expect(titulo(/^Configuração concluída, Beatriz!/)).toBeVisible();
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
  await expect(q.getByTestId("configurar")).toHaveCount(0); // depois do fluxo curto, o convidado não volta à configuração
  // o link vale uma vez só
  await q.goto(link![1]);
  await q.getByLabel(/^Senha/).fill("outra-senha-nova-456");
  await q.getByLabel("Confirme a senha").fill("outra-senha-nova-456");
  await q.getByRole("button", { name: "Definir senha" }).click();
  await expect(q.getByText("Este link expirou ou já foi usado.")).toBeVisible();
  await ctx2.close();
  await ctx.close();
});

test("primeiro acesso: \"Pular tudo\" não reabre sozinho e dá para reabrir em Configurações", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByRole>) => (toque ? l.tap() : l.click());
  await criarConta(p, "Depois E04", `depois.${info.project.name}.${Date.now()}@nitrous.test`);
  await expect(p).toHaveURL(/\/configurar/);
  await clicar(p.getByTestId("cfg-pular-tudo"));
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
  if (await ehCelular(p)) await clicar(p.getByRole("link", { name: /^Empresa/ })); // CEL-17A: no celular o índice abre por grupos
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
  // o endereço antigo leva à configuração nova, também o de uma etapa do passo a passo que não existe mais
  for (const antigo of ["/primeiro-acesso", "/primeiro-acesso?etapa=usuarios"]) {
    await navegar(p, () => p.goto(antigo));
    await expect(p).toHaveURL(/\/configurar/);
    await expect(p.getByTestId("configurar")).toBeVisible();
  }
  await ctx.close();
});
