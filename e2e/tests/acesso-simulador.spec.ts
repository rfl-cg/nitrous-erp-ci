import { provarPergunta } from "./helpers/acesso";
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { aplicarTema, conferirAlturaDeToque, semRolagemLateral } from "./helpers/layout";

// PERM-29 (docs/modulos/permissoes-v2.md §22): a aba «Simulador» responde «a pessoa poderia fazer isto?» e compara duas pessoas, sem gravar nada.
// Roda no computador e nos perfis de toque (a lista `toque` do playwright.config.ts inclui este arquivo). O modo ativo do motor só se liga no
// banco: aqui a empresa está em compat (vale o grupo principal), e a álgebra do modo ativo fica em acesso_perm29_test.go.

test("simulador: pessoa, ação, comparação e sem efeito", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "simulador", empresa: "Simulador E2E", nome: "Gestora Simulador", base }, info);
  const catalogo = (await get("/permissoes")) as { itens: { chave: string }[] }[];
  const chaves = catalogo.flatMap((m) => m.itens.map((i) => i.chave));
  const tem = chaves.find((c) => c.endsWith(".criar"))!;
  const nao = chaves.find((c) => c.endsWith(".excluir"))!;
  const grupo = (await post("/grupos-acesso", { nome: "Caixa simulador", permissoes: [tem] })) as { id: string };
  const lojaId = ((await get("/lojas")) as { id: string }[])[0].id;
  const emailPessoa = emailUnico("pessoa-simulador", info);
  await post("/funcionarios", { nome: "Pessoa Simulador", email: emailPessoa, lojas: [lojaId], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const pessoa = ((await get("/acesso/pessoas")) as { id: string; email: string }[]).find((p) => p.email === emailPessoa)!;
  const gruposAntes = ((await get("/grupos-acesso")) as unknown[]).length;

  await entrar(page, email, { exato: true, titulo: "Gestora" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Simulador" }).click();
  const aba = page.getByTestId("acesso-simulador");
  await expect(aba).toBeVisible();
  await semRolagemLateral(page);

  await aba.getByTestId("sim-pessoa").selectOption(pessoa.id);
  await aba.getByTestId("sim-acao").selectOption(tem);
  if (await page.evaluate(() => window.matchMedia("(pointer: coarse)").matches)) conferirAlturaDeToque((await aba.getByTestId("sim-simular").boundingBox())!.height);
  await aba.getByTestId("sim-simular").click();
  await expect(aba.getByTestId("sim-veredito")).toHaveText("Permitido");

  await aba.getByTestId("sim-acao").selectOption(nao);
  await aba.getByTestId("sim-simular").click();
  await expect(aba.getByTestId("sim-veredito")).toHaveText("Negado");
  await expect(aba.getByTestId("sim-resultado")).toContainText("Pessoa Simulador");

  // comparar a pessoa com ela mesma: sem diferença
  await aba.getByTestId("sim-pessoa-b").selectOption(pessoa.id);
  await aba.getByTestId("sim-comparar").click();
  await expect(aba.getByTestId("sim-comparacao")).toContainText("Sem diferença");
  await semRolagemLateral(page);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `rolagem lateral (${tema})` });
  }

  // nada foi gravado
  expect(((await get("/grupos-acesso")) as unknown[]).length).toBe(gruposAntes);
});

// PERM-21 (§15): a aba «Horário e rede» cadastra uma rede conhecida e guarda a regra do grupo. A empresa está em compat: a regra fica salva,
// sem valer ainda (o aviso diz isso); o corte de verdade é provado em acesso_perm21_test.go.
test("contexto: rede conhecida, regra do grupo e aviso de que ainda não vale", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "contexto", empresa: "Contexto E2E", nome: "Gestora Contexto", base }, info);
  const catalogo = (await get("/permissoes")) as { itens: { chave: string }[] }[];
  const tem = catalogo.flatMap((m) => m.itens.map((i) => i.chave)).find((c) => c.endsWith(".criar"))!;
  const grupo = (await post("/grupos-acesso", { nome: "Caixa contexto", permissoes: [tem] })) as { id: string };

  await entrar(page, email, { exato: true, titulo: "Gestora" });
  await page.goto("/configuracoes/grupos");
  await page.getByRole("tab", { name: "Horário e rede" }).click();
  const aba = page.getByTestId("acesso-contexto");
  await expect(aba).toBeVisible();
  await semRolagemLateral(page);

  await aba.getByTestId("ctx-rede-nome").fill("Escritório");
  await aba.getByTestId("ctx-rede-ips").fill("192.0.2.0/24");
  if (await page.evaluate(() => window.matchMedia("(pointer: coarse)").matches)) conferirAlturaDeToque((await aba.getByTestId("ctx-rede-criar").boundingBox())!.height);
  await aba.getByTestId("ctx-rede-criar").click();
  await expect(aba.getByTestId("ctx-rede-Escritório")).toContainText("192.0.2.0/24");

  await aba.getByTestId("ctx-grupo").selectOption(grupo.id);
  const regra = aba.getByTestId("ctx-regra");
  await expect(regra).toContainText("Só entram em vigor");
  await regra.getByTestId("ctx-rede").selectOption("empresa");
  await provarPergunta(page, () => regra.getByTestId("ctx-salvar").click(), "Alterar regras", () => get(`/acesso/grupos/${grupo.id}/contexto`));
  await expect.poll(async () => ((await get(`/acesso/grupos/${grupo.id}/contexto`)) as { contexto: { so_redes_conhecidas?: boolean } }).contexto.so_redes_conhecidas).toBe(true);
  await semRolagemLateral(page);
  for (const tema of ["light", "dark"]) {
    await aplicarTema(page, tema);
    await semRolagemLateral(page, { mensagem: `rolagem lateral (${tema})` });
  }
});
