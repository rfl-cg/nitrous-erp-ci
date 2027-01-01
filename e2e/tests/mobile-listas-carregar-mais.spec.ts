import { empresaPorApi } from "./helpers/api-empresa";
import { expect, test } from "@playwright/test";
import { entrar } from "./helpers/empresa";
import { API_BASE as base } from "./helpers/ambiente";
import { ehCelular } from "./helpers/navegacao";
import { TEMPO } from "./helpers/tempos";

// PAG-02: telas de lista que ficavam em página única (Intermediadores, Funcionários) paginam como as de PAG-01:
// no toque 30 por vez com «Carregar mais» e «N de TOTAL» perto do título; no computador uma chamada só, sem botão.

function cnpj(n: number) {
  const d = String(10000000 + n).split("").map(Number).concat([0, 0, 0, 1]);
  const dv = (v: number[]) => {
    const pesos = v.length === 12 ? [5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2] : [6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2];
    const r = v.reduce((s, x, i) => s + x * pesos[i], 0) % 11;
    return r < 2 ? 0 : 11 - r;
  };
  d.push(dv(d));
  d.push(dv(d));
  return d.join("");
}

test("Intermediadores e Funcionários mostram o total e carregam mais no toque", async ({ page, request, hasTouch }, info) => {
  test.setTimeout(TEMPO.varredura);
  const api = await empresaPorApi(request, { prefixo: "carregar", empresa: "Carregar mais E2E", nome: "Dono Carregar", base }, info);
  const { email, get } = api;
  const lojas = await get("/lojas");
  const total = 40;
  for (let i = 0; i < total; i++) {
    await api.post("/fiscal/intermediadores", { nome: `Marketplace ${String(i).padStart(2, "0")}`, cnpj: cnpj(i + 1), id_cad_int_tran: `ID-${i}` });
    await api.post("/funcionarios", { nome: `Pessoa Paginada ${String(i).padStart(2, "0")}`, lojas: [lojas[0].id], acesso: { permitir: false } });
  }
  const totalFunc = (await get("/funcionarios?per_page=1")).total as number;
  expect(totalFunc).toBeGreaterThanOrEqual(total);

  await entrar(page, email, { exato: true, titulo: "Dono" });

  const pedidos: string[] = [];
  page.on("request", (q) => {
    const u = new URL(q.url());
    if (q.method() === "GET" && (u.pathname === "/v1/fiscal/intermediadores" || u.pathname === "/v1/funcionarios")) pedidos.push(u.pathname + u.search);
  });

  // ---- Intermediadores ----
  await page.goto("/fiscal/auxiliares?aba=intermediadores");
  const linhas = page.getByTestId("linha-intermediador");
  const botao = page.getByTestId("carregar-mais");
  if (!hasTouch) {
    await expect(linhas).toHaveCount(total);
    await expect(botao).toHaveCount(0);
    expect(pedidos.some((p) => p.includes("/fiscal/intermediadores") && p.includes("per_page=200"))).toBe(true);
  } else {
    await expect(linhas).toHaveCount(30);
    await expect(botao).toHaveText("Carregar mais 10");
    await botao.click();
    await expect(linhas).toHaveCount(total);
    await expect(botao).toHaveCount(0);
  }
  // no celular o total vem por extenso («40 intermediadores»)
  await expect(page.getByText((await ehCelular(page)) ? `${total} intermediadores` : `${total} no total`)).toBeVisible();

  // ---- Funcionários ----
  await page.goto("/cadastros/funcionarios");
  const contagem = page.getByTestId("contagem-lista");
  const pessoas = page.getByText(/^Pessoa Paginada \d+$/);
  if (!hasTouch) {
    await expect(pessoas).toHaveCount(total);
    await expect(botao).toHaveCount(0);
    await expect(contagem).toHaveCount(0);
    return;
  }
  // o dono da conta também é funcionário e vem na ordem da API: a 1ª página tem as 30 primeiras pessoas, não só as criadas aqui
  const primeira = (await get("/funcionarios?page=1&per_page=30")).items as { nome: string }[];
  expect(primeira).toHaveLength(30);
  await expect(pessoas).toHaveCount(primeira.filter((f) => /^Pessoa Paginada \d+$/.test(f.nome)).length);
  await expect(contagem).toHaveText(`30 de ${totalFunc}`);
  await expect(botao).toHaveText(`Carregar mais ${Math.min(30, totalFunc - 30)}`);
  await botao.click();
  await expect(pessoas).toHaveCount(total);
  if (totalFunc > 60) await botao.click();
  await expect(botao).toHaveCount(0);
  await expect(contagem).toHaveCount(0);
});
