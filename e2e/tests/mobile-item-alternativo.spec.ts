import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { conferirAlturaDeToque, verificaLayout } from "./helpers/layout";
import { continuar, escolherCliente } from "./helpers/pedido-passos";
import { caixaBusca, campoBusca, escolherOpcaoToque } from "./helpers/campos";
import { perfil } from "./helpers/perfil";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";
import { abrirParteDoItem } from "./helpers/cadastro";

// ALT-01: item alternativo (substituto sugerido). Cadastro na ficha do produto e, na venda, o chip «Alternativas com saldo» quando a
// quantidade passa do saldo: «Trocar» troca a linha e mantém a quantidade. Roda no computador e nos perfis de toque.

test("item alternativo: cadastro na ficha e troca na linha de venda sem saldo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const touch = perfil(info).toque;
  const { email, get, post } = await empresaPorApi(request, { prefixo: "alt", empresa: "Alternativo E2E", nome: "Dono Alternativo", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const tabela = (await get("/tabelas-preco"))[0].id as string; // produto: o preço vem da tabela (valor_venda só vale para serviço)
  const produto = (nome: string, saldo: string, valor: string) => post("/produtos", { nome, unidade_id: unidades[0].id, custo: "5,00", despesas_acessorias: "0", precos: [{ tabela_id: tabela, valor }], lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: saldo }] });
  const lavanda = await produto("Sabão Lavanda 500 ml", "2", "10,00");
  const rosas = await produto("Sabão Rosas 500 ml", "20", "11,00");
  await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Alternativo", email: "cliente.alt@nitrous.test" });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // ---- ficha: liga o alternativo com observação ----
  await page.goto(`/itens/produtos/${lavanda.id}/editar`);
  await abrirParteDoItem(page, "Detalhes"); // CEL-09B: no celular o cadastro é em partes
  await page.locator("#s-alt").scrollIntoViewIfNeeded();
  await page.getByTestId("alt-adicionar").click();
  const dialogo = page.getByRole("dialog", { name: "Novo alternativo" });
  const buscaAlternativo = "Buscar item substituto";
  await campoBusca(page, touch, buscaAlternativo).click();
  await caixaBusca(page, touch, buscaAlternativo).fill("Rosas");
  await page.getByRole("option", { name: /Sabão Rosas 500 ml/ }).click();
  await dialogo.getByLabel("Observação do alternativo").fill("mesma fragrância, 500 ml");
  await dialogo.getByTestId("alt-salvar").click();
  await expect(page.getByTestId("alt-linha")).toContainText("Sabão Rosas 500 ml");
  await expect(page.getByTestId("alt-linha")).toContainText("mesma fragrância, 500 ml");
  expect((await get(`/produtos/${lavanda.id}/alternativos`)).alternativos).toHaveLength(1);

  // ---- venda: pede 5 e há 2 → o chip oferece o substituto; trocar mantém a quantidade ----
  await page.goto("/orcamentos/novo?completo=1");
  await escolherCliente(page, "Cliente Alternativo");
  await continuar(page);
  const nomeBusca = "Buscar produto por nome, código ou leitor";
  await escolherOpcaoToque(page, touch, nomeBusca, "Lavanda", /Sabão Lavanda 500 ml/);
  await expect(page.getByTestId("alt-chip")).toHaveCount(0); // há saldo para 1: nada a oferecer
  await page.getByLabel("Quantidade de Sabão Lavanda 500 ml").fill("5");
  const chip = page.getByTestId("alt-chip");
  await expect(chip).toBeVisible();
  await expect(chip).toContainText("Alternativas com saldo (1)");
  if (touch) conferirAlturaDeToque((await chip.boundingBox())!.height);
  await chip.click();
  await expect(page.getByTestId("alt-da-linha")).toContainText("mesma fragrância, 500 ml");
  const trocar = page.getByTestId("alt-trocar");
  if (touch) conferirAlturaDeToque((await trocar.boundingBox())!.height);
  await verificaLayout(page, { minimo: touch ? 44 : 0 });
  await trocar.click();
  await expect(page.getByLabel("Quantidade de Sabão Rosas 500 ml")).toHaveValue("5");
  await expect(page.getByLabel("Valor de Sabão Rosas 500 ml")).toHaveValue("11,00");
  await expect(page.getByTestId("alt-chip")).toHaveCount(0); // com saldo, não há o que oferecer
});
