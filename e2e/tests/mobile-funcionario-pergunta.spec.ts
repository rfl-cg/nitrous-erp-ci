import { expect, test } from "@playwright/test";
import { provarPergunta } from "./helpers/acesso";
import { API_BASE as base } from "./helpers/ambiente";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar, SENHA } from "./helpers/empresa";

// CEL-17: no celular, mudar o acesso ou um limite do funcionário pergunta antes; «Cancelar» não grava (conferido pela API).
// No computador e no tablet grava direto, como sempre.
test("funcionário: desconto máximo, código de gerente e inativação perguntam antes no celular", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "func-perg", empresa: "Pergunta Funcionário E2E", nome: "Operador Pergunta", base }, info);
  const loja = (await get("/lojas"))[0].id as string;
  const grupo = (await post("/grupos-acesso", { nome: "Balcão", permissoes: ["cadastros.clientes.ver"] })).id as string;
  const id = (await post("/funcionarios", { nome: "Rui Balcão", email: `rui.${email}`, lojas: [loja], acesso: { permitir: true, grupo_id: grupo, senha: SENHA } })).id as string;
  const ficha = () => get(`/funcionarios/${id}`) as Promise<{ ativo: boolean; desconto_max_pct: string; codigo_gerente_definido: boolean }>;
  await entrar(page, email, { exato: true, titulo: "Operador" });
  await page.goto(`/cadastros/funcionarios/${id}`);
  const salvar = () => page.getByTestId("salvar").click();

  await page.getByLabel("Desconto máximo (%)").fill("10");
  await provarPergunta(page, salvar, "Alterar limites", ficha);
  await expect.poll(async () => Number((await ficha()).desconto_max_pct)).toBe(10);

  await page.goto(`/cadastros/funcionarios/${id}`);
  await page.getByLabel("Código de gerente").fill("8642");
  await provarPergunta(page, salvar, "Alterar limites", ficha);
  await expect.poll(async () => (await ficha()).codigo_gerente_definido).toBe(true);

  await page.goto(`/cadastros/funcionarios/${id}`);
  await page.getByLabel("Situação", { exact: true }).selectOption("false");
  await provarPergunta(page, salvar, "Alterar acesso", ficha);
  await expect.poll(async () => (await ficha()).ativo).toBe(false);
});
