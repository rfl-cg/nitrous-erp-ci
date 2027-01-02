// TEMPORÁRIO (INFRA-77): só fotografa as telas para conferência visual; não fica no pacote.
import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { cadastrarEmpresaNova } from "./helpers/empresa";
import { aplicarTema, emTodasAsLarguras } from "./helpers/layout";
import { perfil } from "./helpers/perfil";
import { TEMPO } from "./helpers/tempos";

const GB = 1024 ** 3;
const LONGO = "Comercial de Materiais de Construção e Ferragens Exemplo do Vale Central Ltda";
const banco = (situacao: "nenhum" | "aguardando") => ({
  tamanho_bytes: 48 * GB,
  conexoes: { total: 12, maximo: 100, ativas: 3 },
  maiores_tabelas: [{ tabela: "movimentos_estoque", bytes: 9 * GB, linhas_estimadas: 1_200_000 }],
  por_empresa: [],
  consultas_lentas: [],
  pg_stat_statements: false,
  versao_postgres: "17",
  backup: {
    configurado: true, ultimo: { nome: "exemplo.dump", bytes: 3 * GB, em: "2030-03-20T06:00:00Z" }, recentes: [], idade_horas: 6,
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

const dominio = {
  ativo: true, falta: [], dominio: "exemplo.test", verificado_em: "2030-03-20T12:00:00Z",
  registros: [
    { tipo: "A/AAAA", nome: "subdominio-com-um-nome-bastante-longo-para-testar.exemplo.test", valores: ["192.0.2.10", "2001:db8:0000:0000:0000:0000:0000:0001"], situacao: "ok" },
    { tipo: "MX", nome: "exemplo.test", valores: [], situacao: "ausente" },
    { tipo: "NS", nome: "exemplo.test", valores: [], situacao: "sem_informacao" },
  ],
  email: [
    { chave: "spf", titulo: "SPF (servidores autorizados)", situacao: "ok", detalhe: "v=spf1 include:envio.exemplo.test -all" },
    { chave: "dmarc", titulo: "DMARC (política de recusa)", situacao: "atencao", detalhe: "v=DMARC1; p=none; rua=mailto:relatorios-de-autenticacao@exemplo.test" },
    { chave: "dkim", titulo: "DKIM (assinatura)", situacao: "ausente", detalhe: "Nenhum seletor encontrado." },
  ],
  registro: { situacao: "atencao", vence_em: "2030-04-01T00:00:00Z", dias: 12, detalhe: "" },
  certificados: [{ chave: "erp", titulo: "ERP", detalhe: "", vence_em: "2030-06-01T00:00:00Z", dias: 73 }, { chave: "console", titulo: "Console", detalhe: "" }],
};

const status = (avisado: boolean) => ({
  publicada: false, link: "http://exemplo.test/status",
  componentes: [{ id: "sistema", nome: "Sistema", estado: "sem_medicao" }],
  incidentes: [{ id: "m1", tipo: "manutencao", impacto: "manutencao", titulo: "Atualização programada do banco de dados e dos serviços de integração", componentes: ["sistema"], inicio: "2030-03-25T01:00:00Z", atualizacoes: [{ em: "2030-03-20T12:00:00Z", texto: "O sistema ficará em consulta." }], aviso_no_erp: avisado }],
  disponibilidade: [{ mes: "2030-03", percentual: 99.87, minutos_fora: 35, minutos_manutencao: 120, medido_desde: "2030-03-02T03:00:00Z", parcial: true }],
});


async function foto(page: Page, info: TestInfo, nome: string) {
  const { larguras, toque } = perfil(info);
  await emTodasAsLarguras(page, async ({ width, tema }) => {
    await page.screenshot({ path: `test-results/telas/${nome}-${width}-${tema}.png`, fullPage: !nome.includes("janela"), animations: "disabled" });
  }, { larguras, redimensionar: !toque });
  await aplicarTema(page, "light");
}

test("fotos do console", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo * 2);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await page.route("**/v1/plataforma/banco", (r) => r.fulfill({ json: banco("nenhum") }));
  await irPara(page, /Banco e backups/);
  await expect(page.getByRole("list", { name: "Crescimento por empresa" })).toBeVisible();
  await foto(page, info, "banco");
  for (const botao of ["Fazer backup agora", "Testar restauração"]) {
    await page.getByRole("button", { name: botao }).click();
    await expect(page.getByRole("dialog", { name: botao })).toBeVisible();
    await foto(page, info, `banco-janela-${botao.startsWith("Fazer") ? "backup" : "restauracao"}`);
    await page.getByRole("dialog", { name: botao }).getByRole("button", { name: /Cancelar|Fechar/ }).first().click();
  }
  await irPara(page, /Domínio e certificados/);
  await expect(page.getByText("Conferência não configurada")).toBeVisible();
  await foto(page, info, "dominio-desligado");
  await page.route("**/v1/plataforma/dominio", (r) => r.fulfill({ json: dominio }));
  await irPara(page, /Visão geral/);
  await irPara(page, /Domínio e certificados/);
  await expect(page.getByRole("list", { name: "Registros de DNS" })).toBeVisible();
  await foto(page, info, "dominio-dados");
  await page.route("**/v1/plataforma/status", (r) => r.fulfill({ json: status(false) }));
  await irPara(page, /Página de status/);
  await expect(page.getByRole("list", { name: "Disponibilidade mensal" })).toBeVisible();
  await foto(page, info, "status");
  await page.getByRole("button", { name: /^Publicar aviso no ERP:/ }).click();
  await foto(page, info, "status-janela-aviso");
});

test("foto da faixa de manutenção no ERP", async ({ page }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  await page.route("**/v1/avisos-plataforma", (r) => r.fulfill({ json: [{ id: "aviso-77", nivel: "manutencao", titulo: "Atualização programada do banco de dados e dos serviços de integração", texto: "Manutenção programada com início em 25/03/2030 22:00. O sistema ficará disponível somente para consulta durante a atualização.", termina_em: "2030-03-26T05:00:00Z" }] }));
  await cadastrarEmpresaNova(page, `Loja da Faixa ${Date.now()}`, "faixa77");
  await expect(page.getByRole("region", { name: "Avisos da plataforma" })).toBeVisible();
  await foto(page, info, "erp-faixa");
});
