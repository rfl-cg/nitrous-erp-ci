import { empresaPorApi } from "./helpers/api-empresa";
import { emailUnico, entrar, SENHA } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { emailsPara, textoDoEmail } from "./helpers/mailpit";
import { hoje, somarDias } from "./datas";
import { perfil } from "./helpers/perfil";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// IA-03: resumo diário. Configura na tela, a rotina da empresa roda duas vezes (uma só vez por dia), a prévia chega no sino e por e-mail, e o item
// do resumo abre o Assistente com a pergunta pronta. A API do E2E usa o provedor FALSO (NITROUS_AI_FAKE): nunca fala com a DeepSeek.
// Roda no computador e em todos os perfis de toque (o nome mobile-*.spec.ts liga os três).

test("resumo diário: configurar, rodar uma vez por dia, prévia no sino e por e-mail, «Perguntar sobre isto»", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const { email, get, post } = await empresaPorApi(request, { prefixo: "resumo", empresa: "Resumo E2E", nome: "Operador Resumo", base }, info);

  // dados do dia: um produto abaixo do mínimo e uma conta a pagar atrasada (os números do resumo vêm do sistema, não da IA)
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  await post("/produtos", { nome: "Arroz do resumo", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", lojas: [{ loja_id: lojas[0].id, minimo: "5", maximo: "100", atual: "1" }] });
  const aluguel = await planoDeContas({ get }, "despesa");
  const boleto = await formaDePagamento({ get }, "boleto");
  const conta = await contaBancaria({ get });
  const atrasada = somarDias(hoje(), -5);
  await post("/financeiro/contas-a-pagar", { descricao: "Aluguel atrasado do resumo", competencia: atrasada, vencimento: atrasada, valor: "1.234,56", plano_conta_id: aluguel, forma_pagamento_id: boleto, conta_bancaria_id: conta });

  await entrar(page, email, { exato: true, titulo: "Operador" });

  // configuração na tela
  await page.goto("/configuracoes/resumo-diario");
  await expect(page.getByRole("heading", { level: 1, name: "Resumo diário" })).toBeVisible();
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });
  const ativo = page.getByRole("switch", { name: "Enviar o resumo diário" });
  await expect(ativo).toHaveAttribute("aria-checked", "false");
  await ativo.click();
  await page.getByLabel("Horário (Brasília)").fill("08:15");
  await page.getByRole("button", { name: "domingo" }).click();
  await page.getByLabel(/Operador Resumo/).check();
  await page.getByRole("button", { name: "Salvar", exact: true }).click();
  await expect(page.getByText("Resumo diário salvo.")).toBeVisible();
  await page.reload();
  await expect(page.getByRole("switch", { name: "Enviar o resumo diário" })).toHaveAttribute("aria-checked", "true");
  await expect(page.getByLabel("Horário (Brasília)")).toHaveValue("08:15");
  await expect(page.getByRole("button", { name: "domingo" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByLabel(/Operador Resumo/)).toBeChecked();
  await semRolagemLateral(page);

  // a rotina da empresa (só dev/teste) roda duas vezes: o resumo do dia sai uma vez só, no sino e por e-mail
  const antes = new Set((await emailsPara(request, email)).map(({ ID }) => ID));
  for (let i = 0; i < 2; i++) {
    await post("/ia/resumo/executar");
  }
  const novos = async () => (await emailsPara(request, email)).filter(({ ID }) => !antes.has(ID) && true);
  await expect.poll(async () => (await novos()).filter((m) => m.Subject.includes("Resumo de")).length, { timeout: 60_000, intervals: [500, 1000, 2000] }).toBe(1);
  await page.waitForTimeout(1500);
  const msgs = (await novos()).filter((m) => m.Subject.includes("Resumo de"));
  expect(msgs).toHaveLength(1);
  const corpo = await textoDoEmail(request, msgs[0].ID);
  expect(corpo).toContain("R$ 1.234,56");
  expect(corpo).toContain("1 produto");
  const lista = async () => ((await get("/notificacoes?per_page=50")).items as { aviso: string }[]).filter((n) => n.aviso === "resumo_diario");
  expect(await lista()).toHaveLength(1);

  // a prévia chega de novo (outra linha), sem tirar o resumo do dia
  await page.goto("/configuracoes/resumo-diario");
  await page.getByTestId("resumo-previa").click();
  // no celular o envio pergunta antes
  if (perfil(info).celular) await page.getByRole("dialog", { name: "Enviar uma prévia agora?" }).getByRole("button", { name: "Enviar prévia" }).click();
  await expect(page.getByText(/Prévia enviada/)).toBeVisible();
  expect(await lista()).toHaveLength(2);

  // o sino mostra o resumo com os números do sistema e «Perguntar sobre isto»
  await page.getByTestId("sino").click({ force: !!info.project.use.hasTouch });
  const resumo = page.getByTestId("resumo-sino").first();
  await expect(resumo).toBeVisible();
  await expect(resumo.getByTestId("resumo-item").filter({ hasText: "Contas a pagar" })).toContainText("R$ 1.234,56");
  await expect(resumo.getByTestId("resumo-item").filter({ hasText: "Estoque abaixo do mínimo" })).toContainText("1 produto");
  await expect(resumo).toContainText("Números calculados pelo sistema");
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0 });
  await resumo.getByTestId("resumo-item").filter({ hasText: "Estoque abaixo do mínimo" }).getByTestId("resumo-perguntar").click();
  const painel = page.getByTestId("painel-ia");
  await expect(painel).toBeVisible();
  await expect(painel).toContainText("Contexto: Resumo do dia · Estoque abaixo do mínimo");
  await expect(painel.locator(".m.eu").first()).toContainText("Quais produtos estão abaixo do mínimo");
  await expect(painel.locator(".m.ia").first()).toBeVisible();
});

// Quem perdeu a permissão depois de escolhido não tem caixa para desmarcar: a tela tira da lista, diz quem saiu e deixa salvar.
test("resumo diário: destinatário sem permissão sai da lista e a tela salva", async ({ page, request }, info) => {
  const { email, get, post, put, cabecalho } = await empresaPorApi(request, { prefixo: "resumosai", empresa: "Resumo Saida E2E", nome: "Operador Saida", base }, info);
  const grupo = await post("/grupos-acesso", { nome: "Resumo saída", permissoes: ["ia.usar"] });
  const lojas = await get("/lojas");
  await post("/funcionarios", { nome: "Rita do Resumo", email: emailUnico("rita", info), lojas: [lojas[0].id], acesso: { permitir: true, grupo_id: grupo.id, senha: SENHA } });
  const rita = (await get("/ia/resumo/config")).usuarios.find((u: { nome: string }) => u.nome === "Rita do Resumo");
  await put("/ia/resumo/config", { ativo: true, hora: "08:00", dias_semana: [1], tipos: ["pagar"], sino: true, email: true, destinatarios: [rita.id] });
  const tirou = await request.put(`${base ?? ""}/v1/grupos-acesso/${grupo.id}`, { headers: cabecalho, data: { nome: "Resumo saída", permissoes: ["cadastros.clientes.ver"] } });
  expect(tirou.ok(), await tirou.text()).toBeTruthy();

  await entrar(page, email, { exato: true, titulo: "Operador" });
  await page.goto("/configuracoes/resumo-diario");
  const saiu = page.getByTestId("resumo-saiu");
  await expect(saiu).toContainText("Rita do Resumo");
  await verificaLayout(page, { minimo: perfil(info).toque ? 44 : 0, formularios: true });
  await page.getByRole("button", { name: "Salvar", exact: true }).click();
  await expect(page.getByText("Resumo diário salvo.")).toBeVisible();
  await expect(saiu).toHaveCount(0);
});
