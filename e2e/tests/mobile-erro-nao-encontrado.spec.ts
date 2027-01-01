// QUAL-40: «… não encontrado» só para o 404. Falha de rede ou 500 mostra o erro com «Tentar de novo» (ou a mensagem da falha), nunca
// «a coisa sumiu». Cinco pontos: a condição de pagamento, o pedido de aprovação do MCP, o relatório personalizado, o vale-compra
// na venda e o item da agenda aberto pelo link do sino. Os ids são UUIDs que não existem: a API de verdade responde 404 (o texto de
// hoje); o 500 é simulado na 1.ª chamada (`falharLista`) e «Tentar de novo» cai no 404 real. Computador e perfis de toque.
import { expect, test } from "@playwright/test";
import { randomUUID } from "node:crypto";
import { apiLogada, cadastrarEmpresa } from "./helpers/empresa";
import { escolherOpcaoToque } from "./helpers/campos";
import { conferirErroDeLista, type CasoDeErro } from "./helpers/erro-lista";
import { falharLista } from "./helpers/falhar-rota";
import { continuar } from "./helpers/pedido-passos";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

test("condição, aprovação do MCP, relatório, vale e agenda: 500 mostra o erro; só o 404 diz «não encontrado»", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { toque } = perfil(info);
  const email = `qual40.${info.project.name}.${Date.now()}@nitrous.test`;
  await cadastrarEmpresa(page, "Erro Nao Encontrado", email);

  const CASOS: CasoDeErro[] = [
    {
      nome: "editar condição de pagamento",
      url: `/configuracoes/condicoes-pagamento/${randomUUID()}`,
      api: /\/v1\/financeiro\/condicoes-pagamento\/[0-9a-f-]{36}(\?|$)/,
      erro: "Não foi possível carregar a condição de pagamento",
      // depois do «Tentar de novo» a API responde 404: o texto de hoje
      depois: (p) => p.getByText("Condição não encontrada."),
    },
    {
      nome: "pedido de aprovação do MCP",
      url: `/configuracoes/aprovacoes-mcp/${randomUUID()}`,
      api: /\/v1\/aprovacoes-mcp\/[0-9a-f-]{36}(\?|$)/,
      erro: "Não foi possível carregar o pedido",
      depois: (p) => p.getByText("Pedido não encontrado."),
    },
    {
      nome: "relatório personalizado",
      url: `/relatorios/personalizados/${randomUUID()}`,
      api: /\/v1\/relatorios-personalizados\/[0-9a-f-]{36}(\?|$)/,
      erro: "Não foi possível carregar o relatório",
      depois: (p) => p.getByText("Relatório não encontrado"),
    },
  ];
  for (const c of CASOS) await test.step(`${c.nome}: 500 e depois 404`, () => conferirErroDeLista(page, c, { toque }));

  await test.step("404 direto: o texto de hoje, sem o erro", async () => {
    for (const c of CASOS) {
      await page.goto(c.url);
      await expect(c.depois(page)).toBeVisible();
      await expect(page.getByRole("alert").filter({ hasText: "Não foi possível carregar" })).toHaveCount(0);
    }
  });

  await test.step("agenda: o link do sino com o item que não existe diz «não encontrado»; com a API em 500, a mensagem da falha", async () => {
    const f = await falharLista(page, /\/v1\/agenda\/itens\/[0-9a-f-]{36}(\?|$)/, 1);
    await page.goto(`/agenda?item=${randomUUID()}`);
    await expect(page.getByText(/Falha simulada|Não foi possível abrir o item/).first()).toBeVisible();
    await expect(page.getByText("Item não encontrado.")).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
    await page.goto(`/agenda?item=${randomUUID()}`);
    await expect(page.getByText("Item não encontrado.").first()).toBeVisible();
  });

  await test.step("vale na venda: 500 diz «não foi possível conferir»; só o 404 diz «Vale não encontrado»", async () => {
    // a venda nova com o vale na URL (como a troca): o código é conferido ao abrir o passo do pagamento
    const api = await apiLogada(page.request, email);
    const lojas = await api.chamar("GET", "/lojas");
    await api.chamar("POST", "/clientes", { tipo_pessoa: "PF", nome: "Cliente Vale Erro", email: `vale.${info.project.name}.${Date.now()}@nitrous.test` });
    await api.chamar("POST", "/produtos", { nome: "Produto Vale Erro", custo: "1,00", lojas: [{ loja_id: lojas[0].id, atual: "5" }] });
    const cliente = (await api.chamar("GET", "/clientes?q=Vale%20Erro")).items[0].id as string;
    const abrirPagamento = async () => {
      await page.goto(`/vendas/novo?vale=VC-NAOEXISTE&cliente=${cliente}&clienteNome=${encodeURIComponent("Cliente Vale Erro")}`);
      await continuar(page);
      await escolherOpcaoToque(page, toque, "Buscar produto por nome, código ou leitor", "Produto Vale Erro", /Produto Vale Erro/); // no toque a busca abre numa folha
      await continuar(page);
    };
    const f = await falharLista(page, /\/v1\/vales-compra\/codigo\//, 1);
    await abrirPagamento();
    await expect(page.getByText("Não foi possível conferir o vale. Tente novamente.")).toBeVisible();
    await expect(page.getByText("Vale não encontrado.")).toHaveCount(0);
    expect(f.falhas()).toBe(1);
    await f.parar();
    await abrirPagamento(); // agora a API responde de verdade: 404
    await expect(page.getByText("Vale não encontrado.")).toBeVisible();
  });
});
