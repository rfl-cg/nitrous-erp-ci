import { expect, test } from "@playwright/test";
import { conferirLayout, criarDono, descartarPreenchido, entrarNoConsole, irPara } from "./helpers/console";
import { respostaProblema } from "./helpers/falhar-rota";
import { TEMPO } from "./helpers/tempos";

// Console, «Banco e backups» (CD-29): rotina não instalada (servidor real) e instalada (resposta simulada, datas fixas e nomes longos).
const GB = 1024 ** 3;
const LONGO = "Comercial de Materiais de Construção e Ferragens Exemplo do Vale Central Ltda";
const resposta = (situacao: "nenhum" | "aguardando") => ({
  tamanho_bytes: 48 * GB,
  conexoes: { total: 12, maximo: 100, ativas: 3 },
  maiores_tabelas: [{ tabela: "movimentos_estoque", bytes: 9 * GB, linhas_estimadas: 1_200_000 }],
  por_empresa: [],
  consultas_lentas: [],
  pg_stat_statements: false,
  versao_postgres: "17",
  backup: {
    configurado: true, ultimo: { nome: "exemplo.dump", bytes: 3 * GB, em: "2030-03-20T06:00:00Z", origem: "agendada" },
    ultimo_agendado: { nome: "exemplo.dump", bytes: 3 * GB, em: "2030-03-20T06:00:00Z", origem: "agendada" }, recentes: [], idade_horas: 6, atrasado: false,
    copia_externa: { configurada: true, ultimo_ok: "2030-03-20T06:10:00Z", detalhe: "", atrasada: false },
    teste_restauracao: { em: "2030-03-17T07:00:00Z", ok: true, duracao_segundos: 540 },
  },
  alertas: [],
  indices_sem_uso: [{ indice: "idx_tabela_com_um_nome_bastante_longo_para_testar_a_quebra_de_linha_exemplo", tabela: "movimentos_estoque", bytes: 2 * GB }],
  estatisticas_desde: "2030-01-01T03:00:00Z",
  consultas_bloqueadas: [{ processo: 4321, operacao: "UPDATE", segundos: 95, bloqueada_por: 1 }],
  crescimento: [
    { id: "a", nome: LONGO, bytes: 6 * GB, variacao_bytes: GB, desde: "2030-02-20" },
    { id: "b", nome: "Empresa sem histórico", bytes: GB },
  ],
  copia_github: { configurado: true, disponivel: true, arquivo: "repositorio-exemplo-2030-03-20-0300-completo.bundle", em: "2030-03-20T06:00:00Z", atrasada: false },
  rotina: {
    instalada: true, sinal_em: "2030-03-20T12:00:00Z",
    pedidos: [
      { tipo: "backup", situacao, pedido_em: situacao === "nenhum" ? undefined : "2030-03-20T12:01:00Z", ultimo_ok: false },
      { tipo: "restauracao", situacao: "nenhum", ultimo_em: "2030-03-17T07:00:00Z", ultimo_ok: true, ultima_duracao_segundos: 540 },
    ],
  },
});

test("sem a rotina no servidor, os pedidos ficam desativados e a tela explica", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /Banco e backups/);
  await expect(page.getByText(/rotina que executa backups sob demanda não está instalada/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Fazer backup agora" })).toBeDisabled();
  await expect(page.getByRole("button", { name: "Testar restauração" })).toBeDisabled();
  await expect(page.getByRole("list", { name: "Cópias de segurança" }).getByRole("listitem")).toHaveCount(5);
  await expect(page.locator(".err-box")).toHaveCount(0);
  await conferirLayout(page, info, "banco-sem-rotina");
});

test("com a rotina: três cópias, diagnóstico e pedido com motivo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  let pedidos = 0;
  let situacao: "nenhum" | "aguardando" = "nenhum";
  await page.route("**/v1/plataforma/banco", (r) => r.fulfill({ json: resposta(situacao) }));
  await page.route("**/v1/plataforma/banco/pedidos", (r) => {
    pedidos += 1;
    if (pedidos === 1) return r.fulfill(respostaProblema(409, "Conflict", { detail: "A rotina não respondeu a tempo. Tente novamente." }));
    situacao = "aguardando";
    return r.fulfill({ status: 202, json: resposta(situacao).rotina });
  });
  await irPara(page, /Banco e backups/);

  await expect(page.getByRole("list", { name: "Crescimento por empresa" })).toContainText(LONGO);
  await expect(page.getByRole("list", { name: "Consultas bloqueadas" })).toContainText("processo 4321");
  await expect(page.getByRole("list", { name: "Índices sem uso" })).toContainText("movimentos_estoque");
  await conferirLayout(page, info, "banco-com-dados");

  await page.getByRole("button", { name: "Fazer backup agora" }).click();
  const janela = page.getByRole("dialog", { name: "Fazer backup agora" });
  await expect(janela).toContainText("2 cópias sob demanda mais recentes");
  await janela.getByLabel("Motivo").fill("cópia antes da manutenção");
  await janela.getByRole("button", { name: "Registrar pedido" }).click();
  await expect(janela.getByText("A rotina não respondeu a tempo. Tente novamente.")).toBeVisible();
  await expect(janela.getByLabel("Motivo")).toHaveValue("cópia antes da manutenção");

  await janela.getByRole("button", { name: "Registrar pedido" }).click();
  await expect(janela).toHaveCount(0);
  await expect(page.getByText(/^Aguardando o servidor desde/)).toBeVisible();
  await expect(page.getByRole("button", { name: "Fazer backup agora" })).toBeDisabled();

  await page.getByRole("button", { name: "Testar restauração" }).click();
  const outra = page.getByRole("dialog", { name: "Testar restauração" });
  await outra.getByLabel("Motivo").fill("conferência mensal");
  await page.goBack();
  await descartarPreenchido(outra);
  await expect(outra).toHaveCount(0);
  expect(pedidos).toBe(2);
});

test("cópia anterior a uma atualização não põe a agenda parada em dia", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  const base = resposta("nenhum");
  const deploy = { nome: "nitrous-deploy-exemplo.dump", bytes: 3 * GB, em: "2030-03-20T11:00:00Z", origem: "deploy" };
  const agendado = { nome: "exemplo.dump", bytes: 3 * GB, em: "2030-03-18T06:00:00Z", origem: "agendada" };
  await page.route("**/v1/plataforma/banco", (r) => r.fulfill({ json: { ...base, backup: { ...base.backup, ultimo: deploy, ultimo_agendado: agendado, idade_horas: 54, atrasado: true } } }));
  await irPara(page, /Banco e backups/);
  const servidor = page.getByRole("list", { name: "Cópias de segurança" }).getByRole("listitem").filter({ hasText: "No servidor" });
  await expect(servidor).toContainText("cópia anterior a uma atualização");
  await expect(servidor).toContainText("Último backup agendado em");
  await expect(servidor).toContainText("Atrasada");
  await expect(page.getByText("Agenda atrasada", { exact: true })).toBeVisible();
  await conferirLayout(page, info, "banco-agenda-parada");
});
