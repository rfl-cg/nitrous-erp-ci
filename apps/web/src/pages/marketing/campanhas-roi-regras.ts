// Regras compartilhadas de Campanhas (ROI) entre computador/tablet e celular (CEL-16B).
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useMemo, useRef } from "react";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { novoId } from "../../lib/id";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { api, useCan } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { hoje } from "../vendas/comum";

export const BASE_CAMPANHAS_ROI = "/marketing/campanhas-roi";
export const TAMANHO_CAMPANHAS_ROI = 25;

export type CampanhaROIInput = Schemas["CampanhaROIInput"];
export type CustoCampanhaROI = Schemas["CustoCampanhaROI"];

export const novoCustoROI = (): CustoCampanhaROI => ({ data: hoje(), descricao: "", valor: "" });

export const campanhaROIVazia = (): CampanhaROIInput => ({
  nome: "",
  canal: "",
  inicio: hoje(),
  fim: hoje(),
  ativo: true,
  custos: [novoCustoROI()],
});

export function corpoCampanhaROI(detalhe: Schemas["CampanhaROIDetalhe"]): CampanhaROIInput {
  const { nome, canal, inicio, fim, ativo, observacoes, email_campanha_id, custos, versao } = detalhe;
  return { nome, canal, inicio, fim, ativo, observacoes, email_campanha_id, custos, versao };
}

export function useCampanhasROI() {
  const can = useCan();
  const [busca, setBusca] = useEstadoDaTela("mk-roi:busca", "");
  const [pagina, setPagina] = useEstadoDaTela("mk-roi:pagina", 1);
  const [edicao, setEdicao] = useEstadoDaTela<string | undefined>("mk-roi:edicao", undefined);
  // Chave por abertura: fechar descarta o rascunho; girar o aparelho mantém a mesma abertura.
  const [abertura, setAbertura] = useEstadoDaTela("mk-roi:abertura", 0);

  const podeEditar = can("marketing.campanhas.editar");
  const podeVer = podeEditar || can("marketing.campanhas.ver");

  const lista = useQuery({
    queryKey: ["campanhas-roi", busca, pagina],
    enabled: podeVer && edicao === undefined,
    queryFn: () => api.call(api.client.GET(BASE_CAMPANHAS_ROI, { params: { query: { q: busca, page: pagina, per_page: TAMANHO_CAMPANHAS_ROI } } })),
  });

  const detalhe = useQuery({
    queryKey: ["campanha-roi", edicao],
    enabled: podeVer && !!edicao,
    queryFn: () => api.call(api.client.GET("/marketing/campanhas-roi/{id}", { params: { path: { id: edicao! } } })),
  });

  const buscar = useCallback(
    (valor: string) => {
      setBusca(valor);
      setPagina(1);
    },
    [setBusca, setPagina],
  );

  const abrirEdicao = useCallback(
    (id: string) => {
      setAbertura((n) => n + 1);
      setEdicao(id);
    },
    [setAbertura, setEdicao],
  );

  const fecharEdicao = useCallback(() => {
    setAbertura((n) => n + 1);
    setEdicao(undefined);
  }, [setAbertura, setEdicao]);

  const semRedeLista = !lista.data && lista.isPaused && !lista.isError;
  const semRedeDetalhe = !!edicao && !detalhe.data && detalhe.isPaused && !detalhe.isError;

  return {
    can,
    podeEditar,
    podeVer,
    busca,
    buscar,
    pagina,
    paginar: setPagina,
    edicao,
    abertura,
    abrirEdicao,
    fecharEdicao,
    lista,
    detalhe,
    semRedeLista,
    semRedeDetalhe,
  };
}

type RascunhoROI = {
  campanha: CampanhaROIInput;
  chaves: string[];
};

export function useCampanhaROIEditor({
  id,
  abertura,
  inicial,
  editavel,
  aoSalvar,
  celular = false,
}: {
  id: string;
  abertura: number;
  inicial: CampanhaROIInput;
  editavel: boolean;
  aoSalvar: () => void;
  celular?: boolean;
}) {
  const chave = `mk-roi-ed:${id || "nova"}:${abertura}`;
  const inicialJson = useMemo(() => JSON.stringify(inicial), [inicial]);
  const [rascunho, setRascunho] = useEstadoDaTela<RascunhoROI>(chave, () => ({
    campanha: inicial,
    chaves: inicial.custos.map(() => novoId()),
  }));
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${chave}:erros`, {});
  const [erroGeral, setErroGeral] = useEstadoDaTela(`${chave}:erro-geral`, "");
  const [aberta] = useEstadoDaTela(`${chave}:aberta`, () => ({ sim: true }));

  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const irParaErro = useIrParaErro();

  const temInacessivel = inicial.custos.some((c) => c.inacessivel);
  const podeAlterar = editavel && !temInacessivel;
  const campanha = rascunho.campanha;
  const chaves = rascunho.chaves;
  const sujo = JSON.stringify(campanha) !== inicialJson;

  const mudar = useCallback(
    <K extends keyof CampanhaROIInput>(campo: K, valor: CampanhaROIInput[K]) => {
      setRascunho((atual) => ({ ...atual, campanha: { ...atual.campanha, [campo]: valor } }));
    },
    [setRascunho],
  );

  const mudarCusto = useCallback(
    (i: number, valor: Partial<CustoCampanhaROI>) => {
      setRascunho((atual) => ({
        ...atual,
        campanha: {
          ...atual.campanha,
          custos: atual.campanha.custos.map((c, j) => (j === i ? { ...c, ...valor } : c)),
        },
      }));
    },
    [setRascunho],
  );

  const adicionarCusto = useCallback(() => {
    setRascunho((atual) => ({
      campanha: { ...atual.campanha, custos: [...atual.campanha.custos, novoCustoROI()] },
      chaves: [...atual.chaves, novoId()],
    }));
  }, [setRascunho]);

  const removerCusto = useCallback(
    (i: number) => {
      setRascunho((atual) => ({
        campanha: { ...atual.campanha, custos: atual.campanha.custos.filter((_, j) => j !== i) },
        chaves: atual.chaves.filter((_, j) => j !== i),
      }));
    },
    [setRascunho],
  );

  const campanhaRef = useRef(campanha);
  campanhaRef.current = campanha;

  // GRAVA-77: a resposta perdida no cadastro é reenviada com a mesma chave e não cadastra outra campanha
  const intencao = useIntencaoDaTela(`mk-roi-criar:${abertura}`);
  const mutacao = useMutation({
    networkMode: celular ? "always" : "online",
    mutationFn: (corpo: CampanhaROIInput) =>
      id
        ? api.call(api.client.PUT("/marketing/campanhas-roi/{id}", { params: { path: { id } }, body: corpo }))
        : intencao(corpo, (k) => api.call(api.client.POST(BASE_CAMPANHAS_ROI, { params: { header: cabecalhoIdempotencia(k) }, body: corpo }))),
    onSuccess: async () => {
      await Promise.all([
        qc.invalidateQueries({ queryKey: ["campanhas-roi"] }),
        qc.invalidateQueries({ queryKey: ["campanha-roi", id] }),
        qc.invalidateQueries({ queryKey: ["relatorio-roi"] }),
      ]);
      toast("Campanha salva.");
      if (aberta.sim) aoSalvar();
    },
    onError: (erro) => {
      // a resposta pode ter se perdido depois de a campanha ser gravada: as listas são relidas
      void qc.invalidateQueries({ queryKey: ["campanhas-roi"] });
      void qc.invalidateQueries({ queryKey: ["relatorio-roi"] });
      setErros(erro instanceof ApiError ? erro.fields ?? {} : {});
      setErroGeral(erro.message);
      toast(erro.message, "erro");
      if (celular) irParaErro();
    },
  });

  const acaoSalvar = useAcaoUnicaDaTela(`mk-roi-salvar:${abertura}`, async () => {
    setErroGeral("");
    await mutacao.mutateAsync(campanhaRef.current).catch(() => undefined); // melhor-esforço: o aviso sai no onError
  });

  return {
    can,
    campanha,
    chaves,
    erros,
    erroGeral,
    temInacessivel,
    podeAlterar,
    sujo,
    salvando: acaoSalvar.ocupado || mutacao.isPending,
    mudar,
    mudarCusto,
    adicionarCusto,
    removerCusto,
    salvar: acaoSalvar.executar,
    descartar: () => {
      aberta.sim = false;
    },
  };
}

export async function buscarPromocoesVinculo(q: string) {
  return (await api.call(api.client.GET("/marketing/campanhas", { params: { query: { q, per_page: 20 } } }))).items ?? [];
}

export async function buscarContasPagarVinculo(q: string) {
  return (await api.call(api.client.GET("/financeiro/contas-a-pagar", { params: { query: { descricao: q, per_page: 20 } } }))).items ?? [];
}
