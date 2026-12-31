import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { API_BASE as base } from "./helpers/ambiente";
import { abrirParteDoItem } from "./helpers/cadastro";

// OE-12: prazo, pedido mínimo e preço do fornecedor na ficha do produto. Vazio limpa, preenchido troca. Roda no computador e nos perfis de toque.

test("produto: prazo, pedido mínimo e preço do fornecedor na ficha", async ({ page, request }, info) => {
  const { email, get, post } = await empresaPorApi(request, { prefixo: "prodforn", empresa: "Produto Fornecedor E2E", nome: "Dono Produto", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const f = await post("/fornecedores", { tipo_pessoa: "PJ", nome: "Fornecedor Ficha", razao_social: "Fornecedor Ficha Ltda", documento: "04221987000125", email: "ficha@nitrous.test" });
  const forn = f.id as string;
  const p = await post("/produtos", {
    nome: "Produto da ficha", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0",
    fornecedores: [{ fornecedor_id: forn, prazo_dias: 4, preco: "3,50", qtd_minima: "24" }],
    lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "10", atual: "5" }],
  });
  const id = p.id as string;

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto(`/itens/produtos/${id}/editar`);
  await expect(page.getByTestId("forn-prazo_dias-0")).toHaveValue("4");
  await expect(page.getByTestId("forn-qtd_minima-0")).toHaveValue("24");
  await expect(page.getByTestId("forn-preco-0")).toHaveValue("3,5");

  // limpar o preço e trocar o prazo; o pedido mínimo fica
  await abrirParteDoItem(page, "Fornecedores e lojas"); // CEL-09B: no celular o cadastro é em partes
  await page.getByTestId("forn-preco-0").fill("");
  await page.getByTestId("forn-prazo_dias-0").fill("9");
  const salvar = page.getByRole("button", { name: /Salvar produto/ }).first();
  await expect(salvar).not.toHaveAttribute("aria-disabled", "true"); // CEL-09B: o rodapé do celular ignora o toque logo depois de aparecer (toque duplo)
  await salvar.dispatchEvent("click"); // a barra fixa do computador e do tablet não estabiliza para o clique do mouse
  await expect
    .poll(async () => {
      const x = (await get(`/produtos/${id}`)).fornecedores[0];
      return [x.prazo_dias, x.qtd_minima, x.preco ?? null].join("|");
    })
    .toBe("9|24.000|");
});
