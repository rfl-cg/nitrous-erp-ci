// Regras das contagens de estoque (lista, ficha e cíclica), as mesmas no computador e no celular (CEL-12). O estado mora
// no `EstadoDaTela` para sobreviver à troca de vista (aparelho girado, janela estreitada).
import { type Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { lerTodasAsPaginas, salvarCsv } from "../../lib/csv";
import { capitalizar, comFeira, NOMES_DIA_SEMANA, ORDEM_ISO } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { brl, dataHoraBR, plural } from "../../lib/format";
import { qtd } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { useConfirm, useToast } from "../../ui/ui";
import { useExportarCsv } from "../../ui/useExportarCsv";

type Resumo = Schemas["ContagemResumo"];
type Item = Schemas["ContagemItem"];
type ConfigCiclica = Schemas["CiclicaConfig"];
type Tom = "sucesso" | "aviso" | "perigo" | "neutro";

export const STATUS_CONTAGEM: Record<string, { l: string; c: string; tom: Tom }> = {
  aberta: { l: "Aberta", c: "s-wait", tom: "aviso" },
  fechada: { l: "Fechada", c: "s-ok", tom: "sucesso" },
  desfeita: { l: "Desfeita", c: "s-draft", tom: "neutro" },
  cancelada: { l: "Cancelada", c: "s-cancel", tom: "perigo" },
};
export const SITUACAO_CONTAGEM: Record<string, { l: string; c: string }> = {
  bateu: { l: "Conferido", c: "s-draft" },
  diferenca: { l: "Diferença", c: "s-wait" },
  aprovar: { l: "Precisa aprovar", c: "s-cancel" },
  ajustada: { l: "Ajustada", c: "s-ok" },
  desfeita: { l: "Desfeita", c: "s-draft" },
};

export const sinal = (v: string) => (Number(v) > 0 ? `+${qtd(v)}` : Number(v) < 0 ? `−${qtd(v.replace("-", ""))}` : "0");
export const reais = (v: string) => (v === "" ? "—" : Number(v) === 0 ? "—" : `${Number(v) > 0 ? "+" : "−"}${brl(Math.abs(Number(v)))}`);
export const classeSinal = (v: string) => (Number(v) > 0 ? "pos-t" : Number(v) < 0 ? "neg-t" : "");
export const nomeItem = (i: { nome: string; variacao: string }) => (i.variacao ? `${i.nome} · ${i.variacao}` : i.nome);

/** Resumo das contagens fechadas (e desfeitas) de uma lista. */
export function resumoDasContagens(itens: readonly Resumo[]) {
  const fechadas = itens.filter((c) => c.status === "fechada" || c.status === "desfeita");
  const soma = (f: (c: Resumo) => number) => fechadas.reduce((t, c) => t + f(c), 0);
  const produtos = soma((c) => c.produtos);
  const comDif = soma((c) => c.com_diferenca);
  return {
    fechadas,
    produtos,
    bateram: produtos ? Math.round(((produtos - comDif) / produtos) * 100) : null, // guarda-arred: % inteiro, não é dinheiro
    sobra: soma((c) => Number(c.sobra || 0)),
    perda: soma((c) => Number(c.perda || 0)),
  };
}

/** Janela «Nova contagem»: nome, área e a abertura, que leva à contagem. */
export function useNovaContagem() {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const [abrir, setAbrir] = useEstadoDaTela("contagens:nova", false);
  const [nome, setNome] = useEstadoDaTela("contagens:nome", "");
  const [area, setArea] = useEstadoDaTela("contagens:area", "");
  const { executar: criar, ocupado: salvando } = useAcaoUnicaDaTela("contagens-nova", async () => {
    if (!nome.trim()) return;
    try {
      const c = await api.call(api.client.POST("/contagens", { body: { nome: nome.trim(), area: area.trim() || undefined } }));
      setAbrir(false);
      setNome("");
      setArea("");
      // Navega antes de esperar a lista: no toque, a folha fechada volta uma entrada
      // do histórico se nenhuma rota nova tiver sido gravada (ui/layers.ts), e isso
      // desfazia a ida para a contagem quando a recarga da lista demorava.
      toast(`Contagem nº ${c.numero} aberta`);
      void nav({ to: "/estoque/contagens/$id", params: { id: c.id } });
      void qc.invalidateQueries({ queryKey: ["contagens"] });
      void qc.invalidateQueries({ queryKey: ["contagens-cel"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível abrir a contagem agora."), "erro");
    }
  });
  return { abrir, setAbrir, nome, setNome, area, setArea, criar, salvando };
}

export function useExportarContagens(filtros: { loja_id?: string; de?: string; ate?: string }) {
  const can = useCan();
  const toast = useToast();
  const verCustos = can("relatorios.custos.ver");
  return useExportarCsv(async () => {
    const linhas = [["Nº", "Contagem", "Área", "Aberta em", "Situação", "Produtos", "Com divergência", ...(verCustos ? ["Sobra", "Perda"] : [])]];
    const contagens = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET("/contagens", { params: { query: { ...filtros, page, per_page } } })), { porPagina: 200, avisar: toast });
    for (const c of contagens) {
      linhas.push([String(c.numero), c.nome, c.area, dataHoraBR(c.iniciada_em), STATUS_CONTAGEM[c.status]?.l ?? c.status,
        String(c.produtos), String(c.com_diferenca), ...(verCustos ? [c.sobra, c.perda] : [])]);
    }
    salvarCsv(linhas, "contagens.csv");
  }, "Não foi possível exportar as contagens.");
}

/** Uma contagem com as suas ações. `protegido`: a confirmação espera o toque assentar (celular). */
export function useContagem(id: string, protegido: boolean) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: confirmNode } = useConfirm();
  const [soDif, setSoDif] = useEstadoDaTela("contagem:so-divergencia", false);
  const [ocupado, setOcupado] = useEstadoDaTela("contagem:ocupado", "");
  const q = useQuery({
    queryKey: ["contagem", id],
    queryFn: () => api.call(api.client.GET("/contagens/{id}", { params: { path: { id } } })),
    refetchInterval: (c) => (c.state.data?.status === "aberta" ? 10_000 : false),
    placeholderData: keepPreviousData,
  });
  const c = q.data;
  const recarregar = () =>
    Promise.all(
      [["contagem", id], ["contagens"], ["contagens-cel"], ["contagem-ciclica"], ["movimentacoes"], ["movimentacoes-estoque-cel"], ["posicao"]].map((queryKey) => qc.invalidateQueries({ queryKey })),
    );
  const fazer = async (chave: string, f: () => Promise<unknown>, ok: string) => {
    setOcupado(chave);
    try {
      await f();
      await recarregar();
      toast(ok);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível concluir agora."), "erro");
    } finally {
      setOcupado("");
    }
  };

  const verCustos = can("relatorios.custos.ver");
  const itens: Item[] = c?.itens ?? [];
  const lista = itens.filter((i) => !soDif || (i.situacao !== "bateu" && Number(i.ajuste || 0) !== 0));
  const aAjustar = itens.filter((i) => Number(i.ajuste || 0) !== 0 && i.contado !== "").length;
  const sobra = itens.filter((i) => Number(i.valor || 0) > 0).reduce((t, i) => t + Number(i.valor), 0);
  const perda = itens.filter((i) => Number(i.valor || 0) < 0).reduce((t, i) => t + Number(i.valor), 0);
  const comDivergencia = c?.status === "aberta" ? itens.filter((i) => i.contado !== "" && Number(i.ajuste) !== 0).length : (c?.com_diferenca ?? 0);
  const motivoFechar = !c ? undefined : c.pendentes_aprovacao > 0 ? "Aprove ou reconte os produtos com divergência significativa" : c.itens.length === 0 ? "Nenhum item contado ainda" : undefined;
  const motivoDesfazer = !c || c.pode_desfazer ? undefined : "O prazo de 24 horas para desfazer expirou";

  const fechar = async (aprovando: boolean) => {
    if (!c) return;
    const ok = await confirm(
      "Fechar a contagem?",
      `${aAjustar === 0 ? "Nenhum produto com divergência: o estoque não é alterado." : `${aAjustar} ${plural(aAjustar, "produto será ajustado", "produtos serão ajustados")} no estoque${verCustos ? ` (sobra ${brl(sobra)}, perda ${brl(Math.abs(perda))})` : ""}.`}${aprovando ? ` Você aprova também a divergência significativa de ${c.pendentes_aprovacao} ${plural(c.pendentes_aprovacao, "produto", "produtos")}.` : ""} As vendas posteriores à leitura são descontadas da divergência. É possível desfazer em até 24 h.`,
      "Fechar contagem",
      false,
      undefined,
      protegido,
    );
    if (ok) await fazer("fechar", () => api.call(api.client.POST("/contagens/{id}/fechar", { params: { path: { id } }, body: { aprovar_divergencias: aprovando } })), "Contagem fechada");
  };
  const desfazer = async () => {
    const ok = await confirm("Desfazer a contagem?", "Os ajustes são estornados: o saldo de cada produto retorna ao anterior à contagem, sem desfazer as vendas posteriores. O registro fica em Movimentações.", "Desfazer contagem", true, undefined, protegido);
    if (ok) await fazer("desfazer", () => api.call(api.client.POST("/contagens/{id}/desfazer", { params: { path: { id } } })), "Contagem desfeita");
  };
  const cancelar = async () => {
    const ok = await confirm("Cancelar a contagem?", "Nada é lançado no estoque e as leituras permanecem apenas como histórico.", "Cancelar contagem", true, undefined, protegido);
    if (ok) await fazer("cancelar", () => api.call(api.client.POST("/contagens/{id}/cancelar", { params: { path: { id } } })), "Contagem cancelada");
  };
  const recontar = (itemId: string) =>
    fazer("recontar" + itemId, () => api.call(api.client.POST("/contagens/{id}/recontagem", { params: { path: { id } }, body: { item_ids: [itemId] } })), "Recontagem solicitada: o produto aparece na lista do contador");
  const aprovar = (itemId: string) => fazer("aprovar" + itemId, () => api.call(api.client.POST("/contagens/{id}/aprovar", { params: { path: { id } }, body: { item_id: itemId } })), "Divergência aprovada");

  return { q, falhou: q.isError, c, soDif, setSoDif, ocupado, lista, sobra, perda, comDivergencia, motivoFechar, motivoDesfazer, fechar, desfazer, cancelar, recontar, aprovar, confirmNode };
}

// ---------- Contagem cíclica (EST-01) ----------

export const MOTIVO_CICLICA: Record<string, string> = { saldo_negativo: "Saldo negativo", divergencia: "Divergiu na última contagem", curva: "Curva ABC" };
export const CLASSE_CICLICA: Record<string, string> = { A: "s-ok", B: "s-wait", C: "s-draft" };
export const DIAS_CICLICA = ORDEM_ISO.map((d) => capitalizar(comFeira(NOMES_DIA_SEMANA[d]))); // a posição + 1 é o dia ISO que a API guarda

/** Os três dados do painel cíclico, o filtro dos atrasados e o «Aceitar e gerar a contagem». */
export function useContagemCiclica(loja: string | undefined) {
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const ver = can("estoque.contagens.ver");
  // erro-silencioso: erro exibido via ErroCarregar em ContagemCiclica.tsx e celular/ContagemCiclicaCelular.tsx
  const q = useQuery({
    queryKey: ["contagem-ciclica", loja],
    queryFn: () => api.call(api.client.GET("/contagens/ciclica", { params: { query: { loja_id: loja } } })),
    enabled: !!loja && ver,
    staleTime: 5 * 60_000,
  });
  // erro-silencioso: erro exibido via ErroOpcoes em ContagemCiclica.tsx e celular/ContagemCiclicaCelular.tsx
  const cob = useQuery({
    queryKey: ["contagem-ciclica", "cobertura", loja],
    queryFn: () => api.call(api.client.GET("/contagens/ciclica/cobertura", { params: { query: { loja_id: loja } } })),
    enabled: !!loja && ver,
    staleTime: 5 * 60_000,
  });
  const [classe, setClasse] = useEstadoDaTela<"" | "A" | "B" | "C">("ciclica:classe", "");
  const [pagAtr, setPagAtr] = useEstadoDaTela("ciclica:pagina", 1);
  // erro-silencioso: erro exibido via ErroCarregar em ContagemCiclica.tsx e celular/ContagemCiclicaCelular.tsx
  const atr = useQuery({
    queryKey: ["contagem-ciclica", "atrasados", loja, classe, pagAtr],
    queryFn: () => api.call(api.client.GET("/contagens/ciclica/atrasados", { params: { query: { loja_id: loja, classe, page: pagAtr, per_page: 10 } } })),
    enabled: !!loja && ver && (cob.data?.itens ?? 0) > 0,
    staleTime: 5 * 60_000,
  });
  const { executar: aceitar, ocupado: gerando } = useAcaoUnicaDaTela("ciclica-aceitar", async () => {
    try {
      const c = await api.call(api.client.POST("/contagens/ciclica", { body: { loja_id: loja } }));
      toast(`Contagem nº ${c.numero} aberta com ${c.sugeridos.length} ${plural(c.sugeridos.length, "produto", "produtos")}`);
      void nav({ to: "/estoque/contagens/$id", params: { id: c.id } });
      void qc.invalidateQueries({ queryKey: ["contagens"] });
      void qc.invalidateQueries({ queryKey: ["contagens-cel"] });
      void qc.invalidateQueries({ queryKey: ["contagem-ciclica"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a contagem agora."), "erro");
    }
  });
  return { q, cob, atr, classe, setClasse, pagAtr, setPagAtr, aceitar, gerando };
}

type FormCiclica = { ligado: boolean; a: string; b: string; c: string; d: string; t: string; dia: string };

/** Janela «Contagem cíclica»: os ajustes copiados ao abrir são daquela loja, mesmo que o topo mude com a janela aberta. */
export function useAjustarCiclica() {
  const qc = useQueryClient();
  const toast = useToast();
  const [ajuste, setAjuste] = useEstadoDaTela<{ loja: string | undefined; f: FormCiclica } | null>("ciclica:ajuste", null);
  const abrir = (config: ConfigCiclica, loja: string | undefined) =>
    setAjuste({ loja, f: { ligado: config.ligado, a: String(config.freq_a_dias), b: String(config.freq_b_dias), c: String(config.freq_c_dias), d: String(config.divergencia_dias), t: String(config.tamanho_rodada), dia: String(config.dia_semana) } });
  const fechar = () => setAjuste(null);
  const setF = (f: FormCiclica) => setAjuste((a) => (a ? { ...a, f } : a));
  const num = (v: string) => Number.parseInt(v, 10) || 0;
  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela("ciclica-config", async () => {
    if (!ajuste) return;
    const { loja, f } = ajuste;
    try {
      await api.call(api.client.PUT("/contagens/ciclica/config", { body: { loja_id: loja, ligado: f.ligado, freq_a_dias: num(f.a), freq_b_dias: num(f.b), freq_c_dias: num(f.c), divergencia_dias: num(f.d), tamanho_rodada: num(f.t), dia_semana: num(f.dia) } }));
      await qc.invalidateQueries({ queryKey: ["contagem-ciclica"] });
      toast("Contagem cíclica salva");
      fechar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível salvar agora."), "erro");
    }
  });
  return { f: ajuste?.f, setF, abrir, fechar, salvar, salvando };
}
