import { expect, test } from "@playwright/test";
import { conferirLayout, criarDono, entrarNoConsole, irPara } from "./helpers/console";
import { TEMPO } from "./helpers/tempos";

// Console, página de status (CD-31): disponibilidade mensal e aviso de manutenção no ERP (resposta simulada, datas fixas).
const resposta = (avisado: boolean) => ({
  publicada: false, link: "http://exemplo.test/status",
  componentes: [{ id: "sistema", nome: "Sistema", estado: "sem_medicao" }],
  incidentes: [{ id: "m1", tipo: "manutencao", impacto: "manutencao", titulo: "Atualização programada do banco de dados e dos serviços de integração", componentes: ["sistema"], inicio: "2030-03-25T01:00:00Z", atualizacoes: [{ em: "2030-03-20T12:00:00Z", texto: "O sistema ficará em consulta." }], aviso_no_erp: avisado }],
  disponibilidade: [{ mes: "2030-03", percentual: 99.87, minutos_fora: 35, minutos_manutencao: 120, medido_desde: "2030-03-02T03:00:00Z", parcial: true }],
});

test("disponibilidade mensal e publicação do aviso com data e motivo", async ({ page, request }, info) => {
  test.setTimeout(TEMPO.fluxoMuitoLongo);
  const { email, segredo } = await criarDono(page, request, info);
  await entrarNoConsole(page, email, segredo);
  let enviado: { termina_em?: string; motivo?: string } | undefined;
  await page.route("**/v1/plataforma/status", (r) => r.fulfill({ json: resposta(!!enviado) }));
  await page.route("**/v1/plataforma/status/incidentes/m1/aviso", (r) => {
    enviado = r.request().postDataJSON();
    return r.fulfill({ json: resposta(true) });
  });
  await irPara(page, /Página de status/);

  const meses = page.getByRole("list", { name: "Disponibilidade mensal" });
  await expect(meses).toContainText("março de 2030 (período parcial)");
  await expect(meses).toContainText("99,87%");
  await expect(page.getByText(/verificação de fora do servidor não está configurada/)).toBeVisible();
  await conferirLayout(page, info, "status-disponibilidade");

  await page.getByRole("button", { name: /^Publicar aviso no ERP:/ }).click();
  const janela = page.getByRole("dialog", { name: "Publicar aviso no ERP" });
  await janela.getByLabel("Motivo").fill("avisar as empresas");
  await janela.getByRole("button", { name: "Publicar aviso" }).click();
  await expect(janela.getByText("Informe até quando o aviso será exibido.")).toBeVisible();
  expect(enviado).toBeUndefined();
  await janela.getByLabel(/Exibir até/).fill("2030-03-25T02:00");
  await janela.getByRole("button", { name: "Publicar aviso" }).click();
  await expect(janela).toHaveCount(0);
  await expect(page.getByText("Aviso no ERP", { exact: true })).toBeVisible();
  expect(enviado).toEqual({ termina_em: "2030-03-25T02:00", motivo: "avisar as empresas" });
});
