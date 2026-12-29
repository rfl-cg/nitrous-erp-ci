import { expect, test } from "@playwright/test";
import { verificaLayout, semRolagemLateral } from "./helpers/layout";
import { hoje as hojeBR } from "./datas";
import { apiLogada, emailUnico, cadastrarEmpresa } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";
import { perfil } from "./helpers/perfil";

// ENT-05: Vendas › Entregas › Acompanhar o dia. O gestor vê a carga do dia com o andamento (entregues e pendentes), a linha do tempo de cada
// parada e o mapa com as paradas coloridas pela situação; liga os avisos ao cliente («saiu» e «entregue»), desligados por padrão, e o
// texto fica salvo. Roda também nos perfis de toque: sem rolagem lateral e alvos de 44 px.

test("acompanhamento do dia: andamento, linha do tempo, mapa e avisos ao cliente", async ({ page, isMobile }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const minimo = isMobile ? 44 : 0;
  const email = emailUnico("ent.acomp", info);
  await cadastrarEmpresa(page, "Entregas Acompanha E2E", email, { nome: "Admin Acomp" });
  const { get, post, resposta } = await apiLogada(page.request, email);

  // ---- preparo: duas vendas, uma carga otimizada que já saiu, com a 1ª parada entregue ----
  const lojaId = (await get("/lojas"))[0].id as string;
  const tabela = ((await get("/tabelas-preco")) as { id: string; padrao: boolean }[]).find((t) => t.padrao)!.id;
  const item = (await post("/produtos", { nome: "Arroz Acomp", custo: "3,00", precos: [{ tabela_id: tabela, valor: "10.00" }], lojas: [{ loja_id: lojaId, atual: "500" }] })).id as string;
  const formas = (await get("/formas-pagamento")) as { id: string }[];
  const hoje = hojeBR();
  const venda = async (nome: string, rua: string) => {
    const cli = (await post("/clientes", { tipo_pessoa: "PF", nome, enderecos: [{ principal: true, logradouro: rua, numero: "10", bairro: "Barra", cidade: "Salvador", uf: "BA" }] })).id as string;
    return (await post("/vendas", { cliente_id: cli, data: hoje, itens: [{ item_id: item, quantidade: "1" }], parcelas: [{ vencimento: hoje, valor: "10,00", forma_id: formas[0]!.id }] })).id as string;
  };
  const v1 = await venda("Cliente Acomp Um", "Rua Alfa");
  const v2 = await venda("Cliente Acomp Dois", "Rua Beta");
  const func = (await post("/funcionarios", { nome: "Diego Acomp", lojas: [lojaId], acesso: { permitir: false } })).id as string;
  const carga = await post("/entregas", { entregador_id: func, paradas: [{ pedido_id: v1 }, { pedido_id: v2 }] });
  await post(`/entregas/${carga.id}/otimizar`, {});
  const tmp = await resposta("PUT", `/entregas/${carga.id}/separacao`, { conferida_papel: true });
  expect(tmp.ok(), await tmp.text()).toBeTruthy();
  await post(`/entregas/${carga.id}/sair`, {});
  const par = (await get(`/entregas/${carga.id}`)).paradas as { id: string }[];
  await post(`/entregas/${carga.id}/paradas/${par[0]!.id}/chegou`, { lat: -12.97, lng: -38.5 });
  // a entrega exige a prova (foto ou assinatura de quem recebeu): JPEG mínimo, como o provaEntrega dos testes Go
  const jpegMini = "data:image/jpeg;base64," + Buffer.from("\xff\xd8\xff\xe0" + "j".repeat(200), "latin1").toString("base64");
  await post(`/entregas/${carga.id}/paradas/${par[0]!.id}/entregar`, { recebeu_nome: "Ana", foto: jpegMini });

  // ---- o acompanhamento ----
  await page.goto("/vendas/entregas");
  await page.getByTestId("entregas-acompanhar").click();
  await expect(page).toHaveURL(/\/vendas\/entregas\/acompanhamento$/);
  await expect(page.getByTestId("acomp-carga")).toHaveCount(1);
  const celular = perfil(info).celular;
  await expect(page.getByTestId("acomp-contagem")).toContainText(celular ? "1 entregue ·" : "1 entregues");
  await expect(page.getByTestId("acomp-contagem")).toContainText(celular ? "1 pendente ·" : "1 pendentes");
  await expect(page.getByTestId("acomp-contagem")).toContainText("50%");
  await expect(page.getByTestId("acomp-resumo")).toContainText("Cargas em rota");
  await expect(page.getByTestId("acomp-ultimo")).not.toHaveText("—");
  await expect(page.getByTestId("acomp-parada")).toHaveCount(2);
  await expect(page.locator('[data-testid="acomp-parada"][data-status="entregue"]')).toHaveCount(1);
  await expect(page.locator('[data-testid="acomp-parada"][data-status="entregue"]').getByTestId("acomp-evento").last()).toContainText("Entregue");
  await expect(page.getByTestId("acomp-mapa")).toBeVisible();
  await expect(page.getByTestId("acomp-mapa")).toHaveAttribute("data-pinos", /^[2-9]/);
  await expect(page.getByTestId("acomp-atualizado")).toContainText("30 segundos");
  await semRolagemLateral(page);
  await verificaLayout(page, { minimo });

  // ---- os avisos ao cliente: desligados por padrão; o texto fica salvo ----
  await page.getByTestId("acomp-avisos").click();
  await expect(page.getByTestId("acomp-aviso-saida")).not.toBeChecked();
  await expect(page.getByTestId("acomp-aviso-entregue")).not.toBeChecked();
  await page.getByTestId("acomp-aviso-saida").check();
  await page.getByTestId("acomp-texto-saida").fill("Oi [nome_cliente], seu pedido [numero_venda] saiu com [entregador].");
  await page.getByTestId("acomp-avisos-salvar").click();
  await expect(page.getByTestId("acomp-avisos-form")).toHaveCount(0);
  await page.getByTestId("acomp-avisos").click();
  await expect(page.getByTestId("acomp-aviso-saida")).toBeChecked();
  await expect(page.getByTestId("acomp-texto-saida")).toHaveValue(/saiu com \[entregador\]/);
  await expect(page.getByTestId("acomp-aviso-entregue")).not.toBeChecked();
  await verificaLayout(page, { minimo });
});
