import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test, type Page } from "@playwright/test";
import { fazerDepois } from "./helpers/primeiro-acesso";
import { configFiscal, configNfse } from "./helpers/nfse";
import { contaBancaria, formaDePagamento, planoDeContas } from "./helpers/financeiro-api";
import { hoje as hojeBR } from "./datas";
import { entrar } from "./helpers/empresa";
import { confereRota, vigiarConsole, type RotaFumaca } from "./helpers/fumaca";
import { API_BASE as base } from "./helpers/ambiente";
import { TEMPO } from "./helpers/tempos";

// COV-02a — fumaça das rotas de vendas, agenda, financeiro e fiscal que nenhum spec abria (docs/COBERTURA-ROTAS.md).
// Para cada rota: abre (com os dados criados por API, token próprio), espera o título, e confirma sem erro no console,
// sem rolagem lateral (helpers/layout.ts) e com o foco inicial no lugar (nada de campo de texto tomando o foco ao abrir,
// o que abriria o teclado no toque). «Foco inicial» aqui = só isso: o app não move o foco ao navegar, então a fumaça
// confere que nada o toma (campo digitável com foco ou diálogo aberto); não confere o foco em um alvo específico.
// Rotas de edição também conferem que o formulário veio preenchido com o dado criado por API.
// Roda no computador e nos perfis de toque (mobile-*.spec.ts).

const run = Date.now().toString(36) + Math.floor(Math.random() * 1000).toString(36);

test("fumaça: vendas, agenda, financeiro e fiscal abrem limpas", async ({ browser, request }, info) => {
  test.setTimeout(TEMPO.varredura);
  // hasTouch e não isMobile: o perfil tablet-1024 é de toque com isMobile:false
  const toque = !!info.project.use.hasTouch;
  const minimo = toque ? 44 : 0;
  const page: Page = await browser.newPage();
  const erros = vigiarConsole(page);
  try {
    const api = await empresaPorApi(request, { prefixo: "fumaca", empresa: `Fumaça ${info.project.name} ${run}`, nome: "Admin Fumaça", base }, info);
    const { email, get } = api;
    // o preparo usa o `request` à parte: o page.request divide os cookies com a página, e o cookie de sessão da confirmação já a deixaria logada
    await entrar(page, email, { aguardarSaida: true });
    await fazerDepois(page);

    // dados: uma conta a receber e uma NFS-e em rascunho (a configuração fiscal vem antes)
    const conta = await contaBancaria({ get });
    const forma = await formaDePagamento({ get }, "boleto");
    const receita = await planoDeContas({ get }, "receita");
    const receber = await api.chamar("POST", "/financeiro/contas-a-receber", {
      descricao: `Venda fumaça ${run}`, vencimento: hojeBR(), valor: "120,00", forma_pagamento_id: forma, conta_bancaria_id: conta, plano_conta_id: receita,
    });
    await api.chamar("PUT", "/fiscal/config", configFiscal("Serviços Fumaça Ltda", "Serviços Fumaça"));
    await api.chamar("PUT", "/fiscal/nfse/config", configNfse());
    const cli = await api.chamar("POST", "/clientes", { tipo_pessoa: "PF", nome: `Cliente Fumaça ${run}` });
    const nota = await api.chamar("POST", "/fiscal/nfse", { descricao: "Serviço de fumaça", codigo_tributacao: "170101", valor_servicos: "300.00", aliquota_iss: "2.00", tomador: { pessoa_id: cli.id } });

    const rotas: RotaFumaca[] = [
      { caminho: "/vendas/novo-servico", titulo: "Nova venda de serviço" },
      { caminho: "/agenda/equipe", titulo: "Agenda da equipe" },
      { caminho: "/agenda/tarefas", titulo: "Tarefas" },
      { caminho: "/agenda/configuracoes", titulo: "Configurações da agenda" },
      { caminho: `/financeiro/contas-a-receber/${receber.id}/editar`, titulo: "Editar recebimento", preenchido: { campo: page.getByLabel("Descrição do recebimento"), valor: `Venda fumaça ${run}` } },
      { caminho: `/fiscal/nfse/${nota.id}/editar`, titulo: "Editar NFS-e", preenchido: { campo: page.getByTestId("nfse-descricao"), valor: "Serviço de fumaça" } },
    ];
    const todos: string[] = [];
    for (const rota of rotas) todos.push(...(await confereRota(page, rota, erros, minimo)));
    expect(todos, "erros no console").toEqual([]);
  } finally {
    await page.close();
  }
});
