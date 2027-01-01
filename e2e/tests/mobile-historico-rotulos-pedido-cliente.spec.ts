// UX-38: a aba «Histórico» do pedido e a aba «Eventos» da ficha do cliente mostram a ação em português (nunca o código).
// A API de preparo não grava ação de auditoria à mão: as ações entram na resposta do histórico, como se o Go as gravasse
// (as ações reais já são cobertas pelo guarda `scripts/check-rotulos-auditoria.mjs`). Computador e perfis de toque.
import { expect, test } from "@playwright/test";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { hoje } from "./datas";
import { verificaLayout } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";
import { abrirSecao } from "./helpers/pedido-celular";
import { abrirRegistro } from "./helpers/cadastro";

const evento = (n: number, acao: string, dados: unknown = null) => ({ id: `00000000-0000-4000-8000-0000000038${String(n).padStart(2, "0")}`, acao, dados, criado_em: new Date().toISOString(), ator_nome: "Admin", canal: "web" });

test("histórico do pedido e do cliente: ações novas em português, sem código", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque } = perfil(info);
  const email = `ux38.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Rotulos Pedido Cliente", email);
  const api = await apiLogada(page.request, email, { verificarGet: true });
  const lojas = (await api.get("/lojas")) as { id: string }[];
  const unidades = (await api.get("/unidades")) as { id: string }[];
  const item = (await api.post("/produtos", { nome: "Arroz do histórico", unidade_id: unidades[0].id, custo: "10,00", despesas_acessorias: "0", valor_venda: "20,00", lojas: [{ loja_id: lojas[0].id, minimo: "1", maximo: "100", atual: "50" }] })).id as string;
  const cliente = (await api.post("/clientes", { tipo_pessoa: "PF", nome: "Cliente do histórico", email: "cliente.historico@nitrous.test" })).id as string;
  const orc = (await api.post("/orcamentos", { cliente_id: cliente, data: hoje(), itens: [{ item_id: item, quantidade: "1" }] })).id as string;

  await page.route(/\/v1\/orcamentos\/[0-9a-f-]{36}\/eventos/, (route) =>
    route.fulfill({ json: [evento(1, "assinado", { nome: "Maria Souza" }), evento(2, "devolucao_registrada"), evento(3, "aprovacao_solicitada"), evento(4, "coisa_nova_do_go")] }));
  await page.route(/\/v1\/clientes\/[0-9a-f-]{36}\/eventos/, (route) =>
    route.fulfill({ json: [evento(5, "venda_liberada", { liberado_por: "Gerente" }), evento(6, "venda_importada_cliente_bloqueado"), evento(7, "coisa_nova_do_go")] }));

  await page.goto(`/orcamentos/${orc}`);
  await abrirSecao(page, info, "Histórico");
  const linhasPedido = page.locator(".timeline-v li");
  await expect(linhasPedido.filter({ hasText: "O documento foi assinado pelo cliente" })).toHaveCount(1);
  await expect(linhasPedido.filter({ hasText: "O documento teve uma devolução registrada" })).toHaveCount(1);
  await expect(linhasPedido.filter({ hasText: "O documento teve a aprovação solicitada" })).toHaveCount(1);
  const desconhecidaPedido = linhasPedido.filter({ hasText: "teve uma atualização do sistema" });
  await expect(desconhecidaPedido).toHaveCount(1);
  await expect(desconhecidaPedido.locator("b")).toHaveAttribute("title", "coisa_nova_do_go");
  await expect(page.locator(".timeline-v")).not.toContainText(/assinado\b(?! pelo)|devolucao_registrada|aprovacao_solicitada|coisa_nova_do_go/);
  await verificaLayout(page, { minimo: toque ? 44 : 0 });

  await page.goto(`/cadastros/clientes/${cliente}`);
  await abrirRegistro(page, "Eventos", "eventos");
  const linhasCliente = page.locator(".timeline.big li");
  await expect(linhasCliente.filter({ hasText: "Venda liberada pelo gerente" })).toHaveCount(1);
  await expect(linhasCliente.filter({ hasText: "Venda importada de canal com o cliente bloqueado" })).toHaveCount(1);
  const desconhecidaCliente = linhasCliente.filter({ hasText: "Atualização do sistema" });
  await expect(desconhecidaCliente).toHaveCount(1);
  await expect(desconhecidaCliente.locator("div").first()).toHaveAttribute("title", "coisa_nova_do_go");
  await expect(page.locator(".timeline.big")).not.toContainText(/venda_liberada|venda_importada|coisa_nova_do_go/);
  await verificaLayout(page, { minimo: toque ? 44 : 0 });
});
