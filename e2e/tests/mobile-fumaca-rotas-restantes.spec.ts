import { expect, test, type Page } from "@playwright/test";
import { empresaPorApi } from "./helpers/api-empresa";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { entrar } from "./helpers/empresa";
import { confereRota, vigiarConsole, type RotaFumaca } from "./helpers/fumaca";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// COV-03 — fumaça das oito rotas que ainda não tinham spec (scripts/cobertura-rotas.mjs): abre, espera o título e confirma sem
// erro no console, sem rolagem lateral, sem foco em campo digitável e sem alvo de toque pequeno (helpers/fumaca.ts).

const run = Date.now().toString(36) + Math.floor(Math.random() * 1000).toString(36);

test("fumaça: fechamentos, importações, reajuste, sugestão, convite e plano abrem limpos", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  const minimo = info.project.use.hasTouch ? 44 : 0;
  const page: Page = await browser.newPage();
  const erros = vigiarConsole(page);
  try {
    const { email } = await empresaPorApi(request, { prefixo: "fumaca3", empresa: `Fumaça três ${info.project.name} ${run}`, nome: "Admin Fumaça", base }, info);
    await entrar(page, email, { aguardarSaida: true });
    await fazerDepois(page);

    const rotas: RotaFumaca[] = [
      { caminho: "/vendas/comissoes/fechamentos", titulo: "Fechamento de comissões" },
      { caminho: "/vendas/importar", titulo: "Importar vendas" },
      { caminho: "/financeiro/contas-a-pagar/importar", titulo: "Importar contas a pagar" },
      { caminho: "/financeiro/contas-a-receber/importar", titulo: "Importar contas a receber" },
      { caminho: "/itens/reajuste-precos", titulo: (info.project.use.viewport?.width ?? 1280) < 768 ? "Reajuste de preços" : "Reajustar preços" },
      { caminho: "/campo/sugestao", titulo: "Sugestão de pedido", esperar: page.getByText("Selecione o cliente primeiro") },
      // token que não existe: a tela explica que o convite não vale (a consulta devolve 404)
      { caminho: "/contador/aceitar?token=convite-inexistente-de-fumaca", titulo: "Convite indisponível", tolera: /404|Failed to load resource/ },
      { caminho: "/plano", titulo: "Plano e período de teste", esperar: page.getByTestId("plano-nome") },
    ];
    const todos: string[] = [];
    for (const rota of rotas) todos.push(...(await confereRota(page, rota, erros, minimo)));
    expect(todos, "erros no console").toEqual([]);
  } finally {
    await page.close();
  }
});
