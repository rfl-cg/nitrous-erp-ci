import { expect, test } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// Console, tela do servidor: estado sem nada configurado (servidor real) e com dados (resposta simulada, datas fixas e nomes longos).
const GB = 1024 ** 3;
const pontos = (dia: string) => Array.from({ length: 24 }, (_, h) => ({ em: `${dia}T${String(h).padStart(2, "0")}:00:00Z`, cpu_pct: 20 + (h % 5) * 8, mem_pct: 60 + (h % 3), load1: 1 }));
const resposta = (periodo: string) => ({
  agora: { disponivel: true, coletado_em: "2030-03-20T12:00:00Z", cpu_pct: 23.4, nucleos: 4, nucleos_pct: [31, 18, 92, 4], mem_total: 16 * GB, mem_usada: 9.8 * GB, disco_total: 200 * GB, disco_usado: 156 * GB, load1: 1.24, rede_rx_bps: 1_200_000, rede_tx_bps: 800_000, uptime_seg: 34 * 86400 },
  cpu_pico_24h_pct: 52,
  serie_24h: pontos("2030-03-20"),
  periodo,
  historico: pontos(periodo === "24h" ? "2030-03-20" : "2030-03-14"),
  pico_cpu: { pct: periodo === "24h" ? 61 : 87, em: "2030-03-20T07:56:00Z", por_hora: periodo === "90d" },
  disco_90_em_dias: 41,
  espaco: [
    { chave: "banco", bytes: 48 * GB, estado: "medido" },
    { chave: "arquivos", bytes: 12 * GB, estado: "parcial", motivo: "limite" },
    { chave: "backups", estado: "nao_configurado", variavel: "NITROUS_CONSOLE_BACKUP_DIR" },
    { chave: "demais", bytes: 96 * GB, estado: "medido" },
  ],
  conteineres_configurado: true,
  conteineres_disponivel: true,
  conteineres: [
    { nome: "nitrous-web-0123456789abcdef0123456789abcdef01234567-exemplo-muito-longo", imagem: "exemplo/repo:abc", versao: "0123456789abcdef0123456789abcdef01234567", estado: "running", situacao: "Up 5 hours", saude: "ok", criado_em: "2030-03-01T00:00:00Z", reinicios: 0, ha: "há 5 horas" },
    { nome: "nitrous-postgres", imagem: "exemplo/banco:17", versao: "17", estado: "exited", situacao: "Exited (1) 2 days ago", saude: "critico", criado_em: "2030-03-01T00:00:00Z", reinicios: 0 },
  ],
  vencimentos: [{ chave: "vps", titulo: "VPS (hospedagem)", detalhe: "data informada por você", vence_em: "2030-12-31T23:59:00Z", dias: 280, editavel: true }],
  producao: { versao: "0123456789", commit: "01234567", subiu_em: "2030-03-18T10:00:00Z", ultima_migration: "2600_exemplo" },
  alertas: [],
});

test("sem as configurações do servidor, a tela nomeia o que falta", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await irPara(page, /VPS e serviços/);
  await expect(page.getByText("Leitura da VPS indisponível")).toBeVisible();
  await expect(page.getByText("Lista de serviços não configurada")).toBeVisible();
  await expect(page.getByText(/NITROUS_CONSOLE_DOCKER_URL/)).toBeVisible();
  const espaco = page.getByRole("list", { name: "Espaço em disco por conteúdo" });
  await expect(espaco.getByRole("listitem")).toHaveCount(4);
  await expect(espaco.getByRole("listitem").filter({ hasText: "Demais arquivos do servidor" })).toContainText("NITROUS_CONSOLE_PROC_DIR");
  await expect(page.locator(".err-box")).toHaveCount(0);
  await conferirLayout(page, info, "servidor-sem-configuracao");
});

test("com dados: núcleos, períodos, previsão, espaço e serviços", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  await page.route("**/v1/plataforma/vps?*", (r) => r.fulfill({ json: resposta(new URL(r.request().url()).searchParams.get("periodo") ?? "24h") }));
  await irPara(page, /VPS e serviços/);

  await expect(page.getByText("Núcleo 3: 92%")).toBeVisible();
  await expect(page.getByRole("meter", { name: /Uso do núcleo/ })).toHaveCount(4);
  await expect(page.getByText(/atinge 90% em cerca de 41 dias/)).toBeVisible();
  await expect(page.getByText(/^Pico nas últimas 24 horas: 61% em 20\/03\/2030/)).toBeVisible();

  const espaco = page.getByRole("list", { name: "Espaço em disco por conteúdo" });
  await expect(espaco).toContainText("Pelo menos 12,0 GB");
  await expect(espaco).toContainText("Não configurado");
  await expect(espaco).toContainText("NITROUS_CONSOLE_BACKUP_DIR");

  await expect(page.getByRole("cell", { name: "há 5 horas" })).toBeVisible();
  await expect(page.getByRole("cell", { name: "Não informado" })).toBeVisible();
  await expect(page.getByRole("cell", { name: "Exited (1) 2 days ago" })).toBeVisible();
  await expect(espaco).toContainText("A contagem parou no limite");
  await conferirLayout(page, info, "servidor-24h");

  const periodo = page.getByRole("group", { name: "Período do gráfico" });
  await expect(periodo.getByRole("button", { name: "24 horas" })).toHaveAttribute("aria-pressed", "true");
  await periodo.getByRole("button", { name: "7 dias" }).click();
  await expect(periodo.getByRole("button", { name: "7 dias" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByText(/^Pico nos últimos 7 dias: 87% em/)).toBeVisible();
  await expect(page).toHaveURL(/#vps\?periodo=7d$/);
  await periodo.getByRole("button", { name: "90 dias" }).click();
  await expect(page.getByText(/^Maior média de 1 hora nos últimos 90 dias: 87% em/)).toBeVisible();
  await conferirLayout(page, info, "servidor-90d");
});
