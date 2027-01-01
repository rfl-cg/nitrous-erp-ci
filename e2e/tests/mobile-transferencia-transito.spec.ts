import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa, emailUnico } from "./helpers/empresa";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

// EST-02: transferência em dois passos, com duas lojas, em todos os perfis (toque e computador).
test("transferência em trânsito: sai da origem, recebe no destino com divergência", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoLongo);
  const email = emailUnico("e02", info);
  await cadastrarEmpresa(page, "Trânsito E02", email, { nome: "Admin E02" });
  const api = await apiLogada(page.request, email);
  const lojas = await api.chamar("GET", "/lojas");
  const destino = await api.chamar("POST", "/lojas", { nome: "Destino E02" });
  const produto = await api.chamar("POST", "/produtos", { nome: "Produto E02", custo: "10,00", lojas: [{ loja_id: lojas[0].id, atual: "20" }] });
  const cfg = await api.chamar("GET", "/estoque/configuracoes");
  await api.chamar("PUT", "/estoque/configuracoes", { ...cfg, transferencia_transito: true });
  const t = await api.chamar("POST", "/transferencias", { loja_origem_id: lojas[0].id, loja_destino_id: destino.id, itens: [{ item_id: produto.id, quantidade: "5" }] });
  expect(t.situacao).toBe("em_transito");

  await page.goto("/estoque/transferencias");
  if (perfil(info).celular) await page.getByRole("button", { name: /Transferência nº/ }).first().click();
  else await page.getByTestId("situacao-transferencia").first().click();
  await expect(page.getByTestId("situacao-detalhe")).toHaveText("Em trânsito");
  await page.getByTestId("receber-transferencia").click();
  await page.getByTestId("qtd-recebida").fill("3");
  await page.getByTestId("confirmar-recebimento").click(); // sem motivo: recusa
  await expect(page.getByText("Informe o motivo da diferença.").first()).toBeVisible();
  await page.getByTestId("motivo-recebimento").fill("Caixa avariada");
  if (perfil(info).toque) await verificaLayout(page, { navegacao: ".top, .gv" });
  await page.getByTestId("confirmar-recebimento").click();
  await expect(page.getByTestId("situacao-detalhe")).toHaveText("Recebida com divergência");
  await expect(page.getByTestId("divergencia-item")).toContainText("Caixa avariada");

  const final = await api.chamar("GET", `/transferencias/${t.id}`);
  expect(final.situacao).toBe("recebida_com_divergencia");
  const saldo = async (loja: string) => (await api.chamar("GET", `/produtos/${produto.id}`)).lojas.find((l: { loja_id: string }) => l.loja_id === loja)?.atual;
  expect(Number(await saldo(lojas[0].id))).toBe(15);
  expect(Number(await saldo(destino.id))).toBe(3);
});
