import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { semRolagemLateralTolerante } from "./helpers/layout";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// OE-32: reserva de estoque por loja (desligada por padrão). A opção liga na tela, o orçamento aprovado segura o saldo e a lista de
// produtos e a linha do pedido mostram o disponível. Com a opção desligada nada aparece. Roda no computador e em todos os perfis de toque.

test("liga a reserva na tela e vê o disponível na lista e na linha do pedido", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxo);
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "reserva", empresa: "Reserva E2E", nome: "Dono Reserva", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const prod = await post("/produtos", { nome: "Cafeteira reserva", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "30,00", lojas: [{ loja_id: lojas[0].id, minimo: "0", maximo: "0", atual: "8" }] });
  const cli = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Reserva", email: "reserva@nitrous.test" });
  const sits = (await get("/situacoes-pedido")) as { id: string; nome: string; etapa: string }[];
  const aprovado = sits.find((s) => s.etapa === "orcamento" && s.nome === "Concretizado")!;
  const orc = await post("/orcamentos", { cliente_id: cli.id, data: "2026-11-08", itens: [{ item_id: prod.id, quantidade: "3" }] });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  // aprovado sem a opção ligada: nada reservado, nenhum disponível na lista
  await put(`/orcamentos/${orc.id}/situacao`, { situacao_id: aprovado.id });
  await page.goto("/itens/produtos");
  await expect(page.getByText("Cafeteira reserva")).toBeVisible();
  await expect(page.getByTestId("disponivel-lista")).toHaveCount(0);

  // liga a reserva da loja na tela de configurações do estoque
  await page.goto("/estoque/auxiliares?aba=config");
  const chave = page.getByRole("switch", { name: `Reservar estoque da loja ${lojas[0].nome}` });
  await expect(chave).toHaveAttribute("aria-checked", "false");
  await chave.click();
  await expect(chave).toHaveAttribute("aria-checked", "true");
  await page.getByRole("button", { name: "Salvar configurações" }).click();
  await expect(page.getByText("Configurações salvas")).toBeVisible();

  // o orçamento já aprovado passou a reservar: 8 − 3 = 5 de disponível na lista
  await page.goto("/itens/produtos");
  await expect(page.getByTestId("disponivel-lista")).toContainText("disp. 5");

  // a linha do pedido mostra o disponível (o pedido salvo abre na revisão, passo 4: a linha está no passo dos produtos)
  const info2 = await get(`/vendas/item/${prod.id}`);
  expect(info2.disponivel).toBe("5.000");
  await page.goto(`/orcamentos/${orc.id}/editar`);
  await page.getByRole("button", { name: "Editar produtos e serviços" }).click();
  await expect(page.getByTestId("disponivel-linha").first()).toContainText("disponível 5");
  // sem rolagem lateral, em qualquer largura (inclui 360 px: a dica «estoque · disponível» quebra de linha em vez de estourar)
  await semRolagemLateralTolerante(page);
  if ((page.viewportSize()?.width ?? 1280) <= 480) {
    const dica = page.getByTestId("disponivel-linha").first();
    const caixa = await dica.boundingBox();
    expect(caixa).not.toBeNull();
    expect(caixa!.x + caixa!.width).toBeLessThanOrEqual((page.viewportSize()?.width ?? 0) + 1);
  }

  // desligar solta a reserva: a lista volta a mostrar só o estoque
  await page.goto("/estoque/auxiliares?aba=config");
  const chave2 = page.getByRole("switch", { name: `Reservar estoque da loja ${lojas[0].nome}` });
  await chave2.click();
  await page.getByRole("button", { name: "Salvar configurações" }).click();
  await expect(page.getByText("Configurações salvas")).toBeVisible();
  await page.goto("/itens/produtos");
  await expect(page.getByText("Cafeteira reserva")).toBeVisible();
  await expect(page.getByTestId("disponivel-lista")).toHaveCount(0);
});
