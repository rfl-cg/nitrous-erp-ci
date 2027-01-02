import { expect, test } from "@playwright/test";
import { provarPergunta } from "./helpers/acesso";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";

// CEL-17: no celular, mudar o acesso ou um limite do funcionário pergunta antes; «Cancelar» não grava (conferido pela API).
// No computador e no tablet grava direto, como sempre.
test("funcionário: desconto máximo, IPs permitidos, código de gerente e inativação perguntam antes no celular", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "func-perg", empresa: "Pergunta Funcionário E2E", nome: "Operador Pergunta", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const grupo = (await post("/grupos-acesso", { nome: "Balcão", permissoes: ["cadastros.clientes.ver"] })).id as string;
  const id = (await post("/funcionarios", { nome: "Rui Balcão", email: `rui.${email}`, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
  const ficha = () => get(`/funcionarios/${id}`) as Promise<{ ativo: boolean; desconto_max_pct: string; codigo_gerente_definido: boolean; ips?: string[] }>;
  await entrar(page, email, { exato: true, titulo: "Operador" });
  await page.goto(`/cadastros/funcionarios/${id}`);
  const salvar = () => page.getByTestId("salvar").click();

  await page.getByLabel("Desconto máximo (%)").fill("10");
  await provarPergunta(page, salvar, "Alterar limites", ficha);
  await expect.poll(async () => Number((await ficha()).desconto_max_pct)).toBe(10);

  // 0% e campo apagado são diferentes: o servidor grava o vazio como 100, sem limite
  await page.goto(`/cadastros/funcionarios/${id}`);
  await page.getByLabel("Desconto máximo (%)").fill("0");
  await provarPergunta(page, salvar, "Alterar limites", ficha);
  await expect.poll(async () => Number((await ficha()).desconto_max_pct)).toBe(0);

  await page.goto(`/cadastros/funcionarios/${id}`);
  await page.getByLabel("Desconto máximo (%)").fill("");
  await provarPergunta(page, salvar, "Alterar limites", ficha, "Rui Balcão passa a não ter limite de desconto nas vendas.");
  await expect.poll(async () => Number((await ficha()).desconto_max_pct)).toBe(100);

  await page.goto(`/cadastros/funcionarios/${id}`);
  await page.getByRole("button", { name: "Adicionar IP" }).click();
  await page.getByLabel("IP permitido 1").fill("192.0.2.10");
  await provarPergunta(page, salvar, "Alterar acesso", ficha, "IPs permitidos");
  await expect.poll(async () => (await ficha()).ips?.length ?? 0).toBe(1);

  await page.goto(`/cadastros/funcionarios/${id}`);
  await page.getByRole("button", { name: "Remover IP 1" }).click();
  await provarPergunta(page, salvar, "Alterar acesso", ficha, "de qualquer endereço de IP");
  await expect.poll(async () => (await ficha()).ips?.length ?? 0).toBe(0);

  await page.goto(`/cadastros/funcionarios/${id}`);
  await page.getByLabel("Código de gerente").fill("8642");
  await provarPergunta(page, salvar, "Alterar limites", ficha);
  await expect.poll(async () => (await ficha()).codigo_gerente_definido).toBe(true);

  await page.goto(`/cadastros/funcionarios/${id}`);
  await page.locator('label:has(> span:text-is("Situação")) select').selectOption("false");
  await provarPergunta(page, salvar, "Alterar acesso", ficha);
  await expect.poll(async () => (await ficha()).ativo).toBe(false);
});
