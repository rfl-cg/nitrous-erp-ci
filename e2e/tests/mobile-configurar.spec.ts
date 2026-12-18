import { expect, test, type Page } from "@playwright/test";
import { criarContaConfirmada } from "./helpers/confirmacao-email";
import { verificaLayoutAssistente, aplicarTema } from "./helpers/layout";
import { SENHA, entrar } from "./helpers/empresa";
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
