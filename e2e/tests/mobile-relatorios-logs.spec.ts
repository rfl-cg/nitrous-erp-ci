import { expect, test } from "@playwright/test";
import { semRolagemLateral } from "./helpers/layout";
import { apiLogada, cadastrarEmpresa, emailUnico, SENHA, entrar } from "./helpers/empresa";
import { TEMPO } from "./helpers/tempos";

// Executado nos projetos de computador, celular e tablet do Playwright.
test("R-13 mostra logs com filtros e sem rolagem lateral", async ({ browser }) => {
 test.setTimeout(TEMPO.fluxoLongo);
 const page = await browser.newPage();
 const email = emailUnico("logs", test.info());
 try {
  await cadastrarEmpresa(page, "Logs R13", email, { nome: "Admin Logs" });
  const { get, post } = await apiLogada(page.request, email);
  await post("/clientes", {tipo_pessoa:"PF",nome:"Cliente Logs",documento:"52998224725"});
  await page.goto("/relatorios/logs/logs");
  await expect(page.getByRole("heading",{name:"Logs do sistema",exact:true})).toBeVisible();
  await expect(page.getByTestId("rel-tabela")).toContainText("IP");
  // LOGS-01: o módulo e a ação em português
  await expect(page.getByTestId("rel-tabela")).toContainText("Cliente");
  await expect(page.getByTestId("rel-tabela")).toContainText("Cadastro criado");
  await page.getByTestId("rel-busca").click();
  await expect(page.getByTestId("filtro-usuario_id")).toBeVisible();
  await expect(page.getByTestId("filtro-acao")).toBeVisible();
  await semRolagemLateral(page, { referencia: "janela" });
  const me = await get("/auth/me");
  const grupo = await post("/grupos-acesso", {nome:"Consulta R13",permissoes:["relatorios.cadastros.ver","cadastros.clientes.ver"]});
  const comumEmail = `comum-${email}`;
  await post("/funcionarios", {nome:"Consulta Logs",email:comumEmail,lojas:[me.loja_atual.id],
   horario:{entrada:"00:00",inicio_almoco:"12:00",fim_almoco:"12:00",saida:"23:59",dias:[0,1,2,3,4,5,6]},
   acesso:{permitir:true,grupo_id:grupo.id,senha:SENHA}});
  const comum = await browser.newPage();
  try {
   await entrar(comum, comumEmail, { exato: true, aguardarSaida: true });
   await comum.goto("/relatorios");
   await expect(comum.getByTestId("relatorio-clientes")).toBeVisible();
   await expect(comum.getByTestId("relatorio-logs")).toHaveCount(0);
  } finally {await comum.close();}

 } finally { await page.close(); }
});
