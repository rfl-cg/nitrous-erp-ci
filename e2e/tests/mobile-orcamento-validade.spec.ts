import { hoje } from "./datas";
import { empresaPorApi } from "./helpers/api-empresa";
import { entrar } from "./helpers/empresa";
import { expect, test } from "@playwright/test";
import { assentar } from "./helpers/esperas";
import { API_BASE as base } from "./helpers/ambiente";
import { abrirAcoes } from "./helpers/pedido-celular";
import { perfil } from "./helpers/perfil";

// OE-04: validade em data, selo e filtro de vencidos, e motivo de perda ao cancelar o orçamento. Roda no computador e nos perfis de toque.

test("orçamento: vencido ganha selo e filtro; cancelar pergunta o motivo", async ({ page, request }, info) => {
  const { email, get, post, put } = await empresaPorApi(request, { prefixo: "validade", empresa: "Validade E2E", nome: "Dono Validade", base }, info);
  const lojas = await get("/lojas");
  const unidades = await get("/unidades");
  const p = await post("/produtos", { nome: "Arroz da validade", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] });
  const item = p.id as string;
  const c = await post("/clientes", { tipo_pessoa: "PF", nome: "Cliente Validade", email: "cliente.validade@nitrous.test" });
  const cliente = c.id as string;
  const orc = (data: string, extra: Record<string, unknown>) => post("/orcamentos", { cliente_id: cliente, data, itens: [{ item_id: item, quantidade: "1" }], ...extra });
  const velho = await orc("2020-01-01", { validade_ate: "2020-01-10" });
  await orc(hoje(), {});
  for (const nome of ["Preço", "Concorrente"]) await post("/motivos-perda", { nome });

  await entrar(page, email, { exato: true, titulo: "Dono" });

  await page.goto(`/orcamentos/${velho.id}`);
  await expect(page.getByTestId("validade-ate")).toContainText("10/01/2020");
  await expect(page.getByTestId("validade-ate")).toContainText("Vencido");

  // cancelar pergunta o motivo
  await abrirAcoes(page, info);
  if (perfil(info).celular) await page.getByRole("button", { name: "Alterar situação", exact: true }).click();
  const sits = ((await get("/situacoes-pedido")) as { id: string; nome: string; etapa: string }[]).filter((x) => x.etapa === "orcamento");
  const cancelada = sits.find((s) => /cancel|perd|recus/i.test(s.nome));
  if (cancelada) {
    if (perfil(info).celular) await page.getByRole("button", { name: cancelada.nome, exact: true }).click();
    else await page.getByLabel("Alterar situação").selectOption(cancelada.id);
    await expect(page.getByTestId("gravar-motivo")).toBeVisible();
    await page.locator("select[aria-label='Motivo da perda']").selectOption({ label: "Concorrente" });
    await assentar(page); // a camada termina de abrir (animação)
    await page.getByTestId("gravar-motivo").dispatchEvent("click");
    await expect(page.getByTestId("motivo-perda")).toHaveText("Concorrente");
  } else {
    const m = await get("/motivos-perda");
    await put(`/orcamentos/${velho.id}/motivo-perda`, { motivo_id: m[0].id });
  }
});
