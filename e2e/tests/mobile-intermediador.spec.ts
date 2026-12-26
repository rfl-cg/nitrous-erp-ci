import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { verificaLayout } from "./helpers/layout";
import { configFiscal } from "./helpers/nfse";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// CV-02: cadastro de intermediadores (Fiscal > Impostos e certificado) e o campo «Intermediador» da NF-e em operação não presencial.
// Roda no computador e nos perfis de toque. Nada toca a SEFAZ: só rascunhos.

test("intermediadores: cadastro, validação e campo na NF-e", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.medio);
  const api = await empresaPorApi(request, { prefixo: "interm", empresa: "Intermediador E2E", nome: "Dono Intermediador", base: base }, info);
  const lojas = await api.get("/lojas");
  const tabelas = await api.get("/tabelas-preco");
  const unidades = await api.get("/unidades");
  await api.put("/fiscal/config", configFiscal("Intermediador Ltda", "Intermediador"));
  const produto = await api.post("/produtos", {
    nome: "Arroz 5 kg", ncm: "10063021", origem: 0, unidade_id: unidades.find((u: { sigla: string }) => u.sigla === "UN").id, custo: "10,00",
    precos: [{ tabela_id: tabelas[0].id, valor: "20,00" }], lojas: [{ loja_id: lojas[0].id, atual: "50" }],
  });
  const natureza = (await api.get("/fiscal/naturezas?per_page=100")).items.find((n: { nome: string }) => n.nome === "Venda de mercadoria");

  await entrar(page, api.email, { exato: true, titulo: "Dono" });

  // ---- cadastro ----
  await page.goto("/fiscal/auxiliares?aba=intermediadores");
  await expect(page.getByRole("heading", { level: 1, name: "Impostos e certificado" })).toBeVisible();
  await expect(page.getByText("Nenhum intermediador")).toBeVisible();
  await page.getByTestId("novo-intermediador").click();
  const modal = page.getByRole("dialog", { name: "Novo intermediador" });
  await modal.getByLabel("Nome do intermediador").fill("Mercado Livre");
  await modal.getByLabel("CNPJ do intermediador").fill("12345678000100");
  await modal.getByLabel("Identificador no intermediador").fill("VEND-E2E");
  await page.getByTestId("salvar-intermediador").click();
  await expect(modal.getByText("CNPJ inválido.")).toBeVisible();
  await modal.getByLabel("CNPJ do intermediador").fill("03007331000141");
  await page.getByTestId("salvar-intermediador").click();
  await expect(modal).toBeHidden();
  const linha = page.getByTestId("linha-intermediador");
  await expect(linha).toHaveCount(1);
  await expect(linha).toContainText("Mercado Livre");
  await expect(linha).toContainText("03.007.331/0001-41");
  await expect(linha).toContainText("VEND-E2E");
  if (hasTouch) await verificaLayout(page, { formularios: true });

  // ---- NF-e com intermediador ----
  const lista = (await api.get("/fiscal/intermediadores")).items;
  expect(lista).toHaveLength(1);
  const ml = lista[0];
  const nota = await api.post("/fiscal/nfe", {
    natureza_id: natureza.id, presenca: 2, ind_intermed: 1, intermediador_id: ml.id,
    destinatario: { documento: "11444777000161", nome: "Comercial Serra Ltda", ie: "111222333", cep: "01310100", logradouro: "Avenida Paulista", numero: "1000", bairro: "Bela Vista", cidade: "São Paulo", codigo_municipio: "3550308", uf: "SP" },
    itens: [{ item_id: produto.id, quantidade: "2", valor_unit: "20,00" }],
  });
  expect(nota.ind_intermed).toBe(1);
  await page.goto(`/fiscal/nfe/${nota.id}/editar`);
  await expect(page.getByRole("heading", { name: "Editar NF-e" })).toBeVisible();
  const intermediador = page.getByLabel("Intermediador", { exact: true });
  await expect(intermediador).toHaveValue(ml.id);
  await expect(page.getByLabel("Identificador no intermediador")).toHaveAttribute("placeholder", "VEND-E2E");

  // presencial (1): o campo continua e a nota sai com indIntermed 0 (B25c-10)
  await page.getByLabel("Atendimento").selectOption("1");
  await expect(intermediador).toHaveValue("0");
  await page.getByLabel("Atendimento").selectOption("5");
  await expect(intermediador).toHaveCount(0);
  await page.getByTestId("salvar-nota").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("NF-e nº");
  let salva = await api.get(`/fiscal/nfe/${nota.id}`);
  expect(salva.presenca).toBe(5);
  expect(salva.ind_intermed).toBeNull();
  expect(salva.intermediador_id).toBeNull();

  // volta a internet: sem escolher, assume «sem intermediador»; com o marketplace, informa o intermediador e um identificador só desta nota
  await page.goto(`/fiscal/nfe/${nota.id}/editar`);
  await page.getByLabel("Atendimento").selectOption("2");
  await expect(page.getByLabel("Intermediador", { exact: true })).toHaveValue("0");
  await page.getByLabel("Intermediador", { exact: true }).selectOption(ml.id);
  await page.getByLabel("Identificador no intermediador").fill("LOJA-NOTA-7");
  await page.getByTestId("salvar-nota").click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText("NF-e nº");
  salva = await api.get(`/fiscal/nfe/${nota.id}`);
  expect(salva).toMatchObject({ presenca: 2, ind_intermed: 1, intermediador_id: ml.id, intermediador_cnpj: "03007331000141", id_cad_int_tran: "LOJA-NOTA-7" });
  if (hasTouch) await verificaLayout(page);

  // o intermediador em uso não se exclui
  await page.goto("/fiscal/auxiliares?aba=intermediadores");
  await expect(page.getByTestId("linha-intermediador")).toContainText("1");
  await page.getByRole("button", { name: "Excluir Mercado Livre" }).click();
  await page.getByRole("button", { name: "Excluir", exact: true }).click();
  await expect(page.getByText(/não pode ser excluído/).first()).toBeVisible();
});
