import { expect, test, type Page } from "@playwright/test";
import { criarContaConfirmada } from "./helpers/confirmacao-email";
import { verificaLayout, verificaLayoutAssistente, aplicarTema } from "./helpers/layout";
import { SENHA, apiLogada, entrar } from "./helpers/empresa";
import { contextoDoPerfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// ONB-01: «Configurar o Nitrous». Código do e-mail → Olá → CNPJ → ramo → lojas → marca, com «Pular», retomada em outro
// aparelho e «Terminar depois». Roda no computador e em todos os perfis de toque (specs `mobile-*`). A consulta do CNPJ é simulada.
const CNPJ = "42407426000104";
const CONSULTA = {
  cnpj: CNPJ, razao_social: "Papelaria Aurora Comercio Ltda", nome_fantasia: "PAPELARIA AURORA", situacao: "ATIVA", cnae: "4761003", email: "contato@aurora.nitrous.test", telefone: "7133334444",
  endereco: { cep: "40020000", logradouro: "RUA DA ALFANDEGA", numero: "120", complemento: "", bairro: "COMERCIO", cidade: "Salvador", uf: "BA" },
};

async function criarConta(p: Page, empresa: string, email: string) {
  // cadastro:ok os testes seguem pela configuração («Olá») e não pelo Início: o cadastrarEmpresa pula tudo e confere o Início
  await p.goto("/cadastro");
  await p.getByLabel("Nome da empresa").fill(empresa);
  await p.getByLabel("Seu nome").fill("Marina " + empresa);
  await p.getByLabel("E-mail").fill(email);
  await p.getByLabel("Senha").fill(SENHA);
  await criarContaConfirmada(p);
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

test("configurar: código → Olá → CNPJ → ramo → lojas → marca, salvo a cada passo e retomado em outro aparelho", async ({ browser }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByTestId>) => (toque ? l.tap() : l.click());
  await p.route("**/v1/consultas/cnpj/*", (r) => r.fulfill({ json: CONSULTA }));
  const email = `marina.${info.project.name}.${Date.now()}@nitrous.test`;
  const rotulo = p.getByTestId("cfg-rotulo");

  // 0 → 1 · o código certo leva direto ao «Olá», sem passar pelo Painel
  await criarConta(p, "Aurora Onb", email);
  await expect(p).toHaveURL(/\/configurar/);
  await expect(p.getByRole("heading", { level: 1, name: /^Olá, Marina\./ })).toBeVisible();
  await expect(p.getByTestId("cfg-pular-tudo")).toBeVisible();
  await expect(rotulo).toContainText("1 de 13");
  for (const tema of ["light", "dark"]) {
    await aplicarTema(p, tema);
    await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  }
  await aplicarTema(p, "light");
  await clicar(p.getByTestId("cfg-continuar"));

  // 2 · CNPJ: a consulta preenche razão social, fantasia, endereço, regime e atividade
  await expect(p.getByRole("heading", { level: 1, name: "Qual é o CNPJ da empresa?" })).toBeVisible();
  await expect(rotulo).toContainText("2 de 13");
  await expect(p.getByTestId("cfg-salvo")).toContainText("Salvo");
  await p.getByTestId("cfg-cnpj").fill(CNPJ);
  await clicar(p.getByTestId("cfg-buscar-cnpj"));
  await expect(p.getByTestId("cfg-auto-0")).toHaveText("Papelaria Aurora Comercio Ltda");
  await expect(p.getByTestId("cfg-auto-1")).toHaveText("Papelaria Aurora");
  await expect(p.getByTestId("cfg-auto-2")).toContainText("Salvador/BA");
  await expect(p.getByTestId("cfg-auto-3")).toContainText("Simples Nacional");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-continuar")); // «Está certo»

  // 3 · ramo: «Atacado» deixa à mão as tabelas de preço; sem ramo, não continua
  await expect(p.getByTestId("cfg-seg-atacado")).toBeVisible();
  await expect(p.getByTestId("cfg-continuar")).toBeDisabled();
  await clicar(p.getByTestId("cfg-seg-atacado"));
  await expect(p.getByTestId("cfg-adj")).toContainText("Tabelas de preço e prazos");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-continuar"));

  // 4 · lojas: a principal veio do CNPJ; adiciona outra
  await expect(p.getByTestId("cfg-loja-principal")).toContainText("Papelaria Aurora");
  await expect(p.getByTestId("cfg-loja-principal")).toContainText("Principal");
  await clicar(p.getByTestId("cfg-add-loja"));
  await p.getByTestId("cfg-nova-nome").fill("Depósito Centro");
  await clicar(p.getByTestId("cfg-nova-salvar"));
  await expect(p.getByTestId("cfg-loja")).toContainText("Depósito Centro");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-continuar"));

  // 5 · marca: logomarca, tema e densidade com prévia ao vivo
  await expect(p.getByRole("heading", { level: 1, name: "A cara da empresa" })).toBeVisible();
  await expect(rotulo).toContainText("5 de 13");
  await p.getByTestId("cfg-logo-arquivo").setInputFiles({ name: "marca.png", mimeType: "image/png", buffer: Buffer.from(await png(p), "base64") });
  await expect(p.getByTestId("cfg-logo-img")).toBeVisible();
  await clicar(p.getByRole("button", { name: "Escuro", exact: true }));
  await expect(p.locator("html")).toHaveAttribute("data-theme", "dark");
  await clicar(p.getByRole("button", { name: "Compacta", exact: true }));
  await expect(p.locator("html")).toHaveAttribute("data-density", "compact");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByRole("button", { name: "Claro", exact: true }));
  await clicar(p.getByTestId("cfg-continuar"));

  // ONB-03 · 10 a 13: conectar, proteger, no bolso e tour (aqui pulados); o rótulo conta os 13 passos do servidor
  const titulo = (nome: string) => p.getByRole("heading", { level: 1, name: nome });
  await expect(titulo("Conectar seus canais")).toBeVisible();
  await expect(rotulo).toContainText("10 de 13");
  // §10, item 3: fechou aqui e entrou de outro aparelho → «Retomar» leva a este passo, não a um que ainda não tem tela
  const meio = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const r = await meio.newPage();
  await entrar(r, email, { exato: true, aguardarSaida: true });
  await r.goto("/configurar");
  await expect(r.getByRole("heading", { level: 1, name: /^Bem-vindo de volta/ })).toBeVisible();
  await expect(r.locator(".cfg-lead")).toContainText("Você parou em Conectar");
  await (toque ? r.getByTestId("cfg-continuar").tap() : r.getByTestId("cfg-continuar").click());
  await expect(r.getByRole("heading", { level: 1, name: "Conectar seus canais" })).toBeVisible();
  await meio.close();
  await expect(p.getByTestId("cfg-canais").locator("li")).toHaveCount(4);
  await clicar(p.getByTestId("cfg-conectar-email"));
  await expect(p.getByRole("dialog", { name: "E-mail da loja" })).toBeVisible();
  await p.keyboard.press("Escape");
  await expect(p.getByRole("dialog")).toHaveCount(0);
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-pular"));
  await expect(titulo("Proteja sua conta")).toBeVisible();
  await expect(p.getByTestId("cfg-protecao")).toContainText("Código de entrada");
  await clicar(p.getByTestId("cfg-celular"));
  await expect(p.getByRole("dialog")).toBeVisible();
  await p.keyboard.press("Escape");
  await expect(p.getByRole("dialog")).toHaveCount(0);
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-pular"));
  await expect(titulo("O Nitrous no seu bolso")).toBeVisible();
  await clicar(p.getByRole("button", { name: "iPhone", exact: true }));
  await expect(p.getByTestId("cfg-instalar-passos")).toContainText("Adicionar à Tela de Início");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-pular"));
  await expect(titulo("Quatro coisas que fazem diferença")).toBeVisible();
  await expect(p.getByTestId("cfg-continuar")).toHaveText("Próxima");
  await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  await clicar(p.getByTestId("cfg-pular"));

  // 14 · «Tudo pronto»
  await expect(titulo("Tudo pronto, Marina!")).toBeVisible();
  await expect(p.getByTestId("cfg-sum-depois").locator('[data-passo="conectar"]')).toContainText("Fazer");
  for (const tema of ["light", "dark"]) {
    await aplicarTema(p, tema);
    await verificaLayoutAssistente(p, toque, { raiz: ".cfg", geral: false });
  }
  await aplicarTema(p, "light");

  // o essencial está no lugar: o servidor guardou cada passo
  await expect(p.getByTestId("cfg-resumo")).toBeVisible();
  for (const id of ["ola", "cnpj", "segmento", "lojas", "marca"]) await expect(p.getByTestId("cfg-resumo").locator(`[data-passo="${id}"]`)).toContainText("Feito");
  const st = await p.evaluate(async () => {
    const t = await (await fetch("/v1/auth/refresh", { method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: "{}" }) /* como o app (lib/session.ts) */).json();
    return (await fetch("/v1/onboarding", { headers: { Authorization: `Bearer ${t.access_token}` } })).json();
  });
  expect(st.feitos).toBe(5);
  expect(st.segmentos).toEqual(["atacado"]);

  // outro aparelho: entra com a mesma conta e a configuração abre em «Retomar», onde parou
  const ctx2 = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const q = await ctx2.newPage();
  await entrar(q, email, { exato: true });
  await expect(q.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ })).toBeVisible({ timeout: 30_000 });
  await q.goto("/configurar");
  await expect(q.getByRole("heading", { level: 1, name: /^Bem-vindo de volta/ })).toBeVisible();
  await verificaLayoutAssistente(q, toque, { raiz: ".cfg", geral: false });
  await q.goto("/configurar?passo=segmento");
  await expect(q.getByTestId("cfg-seg-atacado")).toHaveAttribute("aria-pressed", "true");
  await ctx2.close();

  // «Voltar» leva à tela anterior e o que foi feito continua feito
  await p.goto("/configurar?passo=lojas");
  await expect(p.getByTestId("cfg-loja-principal")).toBeVisible();
  if (!toque) await clicar(p.getByTestId("cfg-voltar"));
  else await p.getByRole("button", { name: "Voltar", exact: true }).first().tap();
  await expect(p.getByTestId("cfg-seg-atacado")).toHaveAttribute("aria-pressed", "true");

  // «Terminar depois» (no computador) e «Agora não» (na retomada) levam ao Início sem perder nada
  await p.goto("/configurar");
  await expect(p.getByRole("heading", { level: 1, name: /^Bem-vindo de volta/ })).toBeVisible();
  await clicar(p.getByTestId("cfg-agora-nao"));
  await expect(p.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ })).toBeVisible();
  await ctx.close();
});

test("configurar: «Pular» deixa o passo como pulado e «Pular tudo» vai para o Início", async ({ browser }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByTestId>) => (toque ? l.tap() : l.click());
  await criarConta(p, "Pular Onb", `pular.${info.project.name}.${Date.now()}@nitrous.test`);
  await clicar(p.getByTestId("cfg-continuar"));
  await expect(p.getByTestId("cfg-cnpj")).toBeVisible();
  await clicar(p.getByTestId("cfg-pular")); // pula o CNPJ
  await expect(p.getByTestId("cfg-seg-varejo")).toBeVisible();
  await p.goto("/configurar");
  await expect(p.getByRole("heading", { level: 1, name: /^Bem-vindo de volta/ })).toBeVisible();
  await expect(p.getByTestId("cfg-pulados")).toContainText("Sua empresa pelo CNPJ");

  // CNPJ inválido ou fora da Receita não trava: a pessoa preenche à mão
  await p.route("**/v1/consultas/cnpj/*", (r) => r.fulfill({ status: 404, json: { title: "Não encontrado", status: 404 } }));
  await p.goto("/configurar?passo=cnpj");
  await p.getByTestId("cfg-cnpj").fill("11222333000181");
  await clicar(p.getByTestId("cfg-buscar-cnpj"));
  await expect(p.getByTestId("cfg-aviso-cnpj")).toContainText("Preencha manualmente");
  await expect(p.getByTestId("cfg-manual")).toBeVisible();

  // «Pular tudo» marca tudo como pulado, dispensa o primeiro acesso antigo e abre o Início
  await p.goto("/configurar?passo=ola");
  await clicar(p.getByTestId("cfg-pular-tudo"));
  await expect(p.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ })).toBeVisible();
  const me = await p.evaluate(async () => {
    const t = await (await fetch("/v1/auth/refresh", { method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: "{}" }) /* como o app (lib/session.ts) */).json();
    return (await fetch("/v1/auth/me", { headers: { Authorization: `Bearer ${t.access_token}` } })).json();
  });
  expect(me.primeiro_acesso).toBe(false);
  await ctx.close();
});

test("configurar: o Início mostra «Continue configurando», com o que falta, e dá para ocultar", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const clicar = (l: ReturnType<typeof p.getByTestId>) => (toque ? l.tap() : l.click());
  const dona = `voltar.${info.project.name}.${Date.now()}@nitrous.test`;
  await criarConta(p, "Voltar Onb", dona);
  await clicar(p.getByTestId("cfg-continuar")); // «Olá»
  await expect(p.getByTestId("cfg-cnpj")).toBeVisible();
  await clicar(p.getByTestId("cfg-pular")); // o CNPJ fica para depois
  await expect(p.getByTestId("cfg-seg-varejo")).toBeVisible();
  await p.goto("/configurar?passo=retomar");
  await clicar(p.getByTestId("cfg-agora-nao"));

  // um quadro só: o que falta da configuração no topo e o checklist de implantação embaixo
  const quadro = p.getByTestId("pn-implantacao");
  const continuar = p.getByTestId("pn-continuar");
  await expect(quadro).toHaveCount(1);
  await expect(continuar).toContainText("Continue configurando");
  await expect(continuar).toContainText(/Faltam \d+ passos para o Nitrous ficar completo\./);
  await expect(continuar.locator('[data-pendencia="cnpj"]')).toHaveText("Sua empresa pelo CNPJ");
  await expect(continuar.locator('[data-pendencia="notas"]')).toBeVisible();
  await expect(continuar.locator('[data-pendencia="ola"]')).toHaveCount(0);
  await expect(quadro.getByText(/\d+ de 8 passos/)).toBeVisible();
  for (const tema of ["light", "dark"]) {
    await aplicarTema(p, tema);
    await verificaLayout(p, toque ? undefined : { navegacao: ".nao-existe-no-desktop" });
  }
  await aplicarTema(p, "light");

  // o chip leva ao passo; «Continuar», à tela «Retomar»
  await clicar(continuar.locator('[data-pendencia="cnpj"]'));
  await expect(p).toHaveURL(/\/configurar\?passo=cnpj/);
  await expect(p.getByTestId("cfg-cnpj")).toBeVisible();
  await p.goto("/");
  await clicar(p.getByTestId("pn-cc-continuar"));
  await expect(p.getByRole("heading", { level: 1, name: /^Bem-vindo de volta/ })).toBeVisible();

  // onde não há aviso push, «No seu bolso» termina pelo «Já instalei»: o passo sai do quadro
  await p.goto("/configurar?passo=bolso");
  await clicar(p.getByTestId("cfg-instalei"));
  await clicar(p.getByTestId("cfg-continuar"));
  await expect(p.getByTestId("cfg-tour")).toBeVisible();
  await p.goto("/");
  await expect(continuar.locator('[data-pendencia="cnpj"]')).toBeVisible();
  await expect(continuar.locator('[data-pendencia="bolso"]')).toHaveCount(0);

  // quem já usava o sistema (sem convite) não passa a ver o quadro porque a administração marcou passos
  // (grupo sem venda: o perfil vendedor abriria direto no Modo vendedor no celular e no tablet, fora do Início)
  const antigo = `antigo.${info.project.name}.${Date.now()}@nitrous.test`;
  const api = await apiLogada(request, dona, { verificarGet: true });
  const grupo = await api.post("/grupos-acesso", { nome: "Cadastro", permissoes: ["cadastros.clientes.ver"] });
  const lojas = await api.get("/lojas");
  await api.post("/funcionarios", { nome: "Antigo Cadastrista", email: antigo, lojas: [lojas[0].id], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const ctx3 = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const v = await ctx3.newPage();
  await entrar(v, antigo, { exato: true, aguardarSaida: true });
  const lido = v.waitForResponse((res) => res.url().endsWith("/v1/onboarding") && res.ok());
  await v.goto("/");
  expect((await (await lido).json()).acompanha).toBe(false);
  await expect(v.getByRole("heading", { level: 1, name: /^(Bom dia|Boa tarde|Boa noite), \S/ })).toBeVisible();
  await expect(v.locator("section.pn-impl[aria-busy]")).toHaveCount(0); // o quadro terminou de carregar
  await expect(v.getByTestId("pn-continuar")).toHaveCount(0);
  await ctx3.close();

  // «Ocultar» tira o quadro, com «Desfazer»
  await p.goto("/");
  await clicar(p.getByTestId("pn-cc-ocultar"));
  await expect(p.getByTestId("pn-implantacao")).toHaveCount(0);
  await clicar(p.getByRole("button", { name: "Desfazer" }));
  await expect(p.getByTestId("pn-continuar")).toBeVisible();
  await ctx.close();
});

test("configurar: a empresa antiga que abre Configurações › Primeiro acesso cai no primeiro passo com tela por fazer", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.medio);
  const toque = !!info.project.use.hasTouch;
  const ctx = await contextoDoPerfil(browser, info, { reducedMotion: "reduce" });
  const p = await ctx.newPage();
  const email = `antiga.${info.project.name}.${Date.now()}@nitrous.test`;
  await criarConta(p, "Antiga Onb", email);
  // «já fez o primeiro acesso antigo» e nunca marcou nada na configuração nova
  await (await apiLogada(request, email)).post("/primeiro-acesso/encerrar", { acao: "concluir" });
  await p.goto("/configuracoes");
  const link = p.getByRole("link", { name: /Primeiro acesso/ });
  await (toque ? link.tap() : link.click());
  // os passos 1 a 5 valem como feitos; os de 6 a 9 ainda não têm tela: abre em «Conectar», não em «Tudo pronto»
  await expect(p.getByRole("heading", { level: 1, name: "Conectar seus canais" })).toBeVisible();
  await ctx.close();
});
