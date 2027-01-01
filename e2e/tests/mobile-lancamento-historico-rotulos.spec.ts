// UX-37: a aba «Eventos» (o histórico) do lançamento mostra o rótulo em português de cada ação (nunca o código: `conciliado`, `pix_api_pago`);
// a ação que a tela não conhece mostra «Atualização do sistema», com o código só no `title`. Computador e perfis de toque
// (a regra vem de `perfil(info)`, nunca do nome do perfil).
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { ofx } from "./helpers/ofx";
import { compacta, hoje } from "./datas";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abrirSecaoFin, ehCelularFin } from "./helpers/financeiro-celular";

test("histórico do lançamento: ação conciliada com rótulo e ação desconhecida como «Atualização do sistema»", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque } = perfil(info);
  const email = `ux37.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Rotulos Historico", email);
  const api = await apiLogada(page.request, email, { verificarGet: true });
  const planoId = await planoDeContas(api, "despesa");
  const formaId = await formaDePagamento(api, "boleto");
  const contaId = await contaBancaria(api);
  const lanc = (await api.post("/financeiro/contas-a-pagar", { descricao: "Conta de luz", competencia: hoje(), vencimento: hoje(), valor: "230,00", plano_conta_id: planoId, forma_pagamento_id: formaId, conta_bancaria_id: contaId })).id as string;
  const importado = await page.request.post("/v1/financeiro/extratos", {
    headers: api.cabecalho,
    multipart: { conta_id: contaId, arquivo: { name: "extrato.ofx", mimeType: "application/x-ofx", buffer: Buffer.from(ofx([{ data: compacta(hoje()), valor: "-230.00", fitid: `UX37${Date.now()}`, memo: "CONTA DE LUZ" }]), "latin1") } },
  });
  expect(importado.ok(), await importado.text()).toBeTruthy();
  const extrato = ((await importado.json()) as { extrato_id: string }).extrato_id;
  await api.post(`/financeiro/extratos/${extrato}/lote`, { limite: 1 }); // aceita a sugestão: o lançamento fica conciliado

  // a API de preparo não grava ação de auditoria à mão: a ação desconhecida entra na resposta do histórico, como se o Go gravasse uma nova
  await page.route(/\/v1\/financeiro\/contas-a-pagar\/[0-9a-f-]{36}\/eventos/, async (route) => {
    const resposta = await route.fetch();
    const lista = (await resposta.json()) as Record<string, unknown>[];
    const modelo = lista[0] ?? {};
    await route.fulfill({ response: resposta, json: [...lista, { ...modelo, id: "00000000-0000-4000-8000-000000000037", acao: "coisa_nova_do_go", dados: null }] });
  });
  await page.goto(`/financeiro/contas-a-pagar/${lanc}`);
  await abrirSecaoFin(page, info, "Eventos");
  // só o histórico: a «Linha do tempo» ao lado também é uma `.fin-timeline`
  const historico = ehCelularFin(info)
    ? page.getByTestId("historico-eventos")
    : page.locator(".fsec").filter({ has: page.getByRole("heading", { name: "Histórico" }) }).locator(".fin-timeline");
  const linhas = historico.locator("li");
  await expect(linhas.filter({ hasText: "Conciliado com o extrato" })).toHaveCount(1);
  const desconhecida = linhas.filter({ hasText: "Atualização do sistema" });
  await expect(desconhecida).toHaveCount(1);
  await expect(desconhecida).toHaveAttribute("title", "coisa_nova_do_go");
  await expect(historico).not.toContainText("conciliado");
  await expect(historico).not.toContainText("coisa_nova_do_go");
  await verificaLayout(page, { minimo: toque ? 44 : 0 });
});
