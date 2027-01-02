// Regras e ganchos compartilhados da transferência entre contas (computador, tablet e celular).
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { useCentros } from "../../lib/listas-apoio";
import { parseNum } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { useConfirm, useToast } from "../../ui/ui";
import { ENTIDADES, errosDe, hoje, useFinContas, useFinFormas, useFinPlano, type EntidadeSel, type EntidadeTipo } from "./comum";
import { useErrosDaTela } from "./formulario-da-tela";

export type EntidadeTransf = { tipo: EntidadeTipo; sel: EntidadeSel | null };
export const SEM_ENTIDADE_TRANSF: EntidadeTransf = { tipo: "cliente", sel: null };
// a transferência liga uma pessoa (a API não recebe funcionário)
export const TIPOS_TRANSF = ENTIDADES.filter((e) => e.value !== "funcionario");

export type EstadoTransf = {
  origem: string;
  planoO: string;
  centroO: string;
  destino: string;
  planoD: string;
  centroD: string;
  valor: string;
  forma: string;
  venc: string;
  comp: string;
  desc: string;
  obs: string;
};

export const transfVazia = (): EstadoTransf => ({
  origem: "",
  planoO: "",
  centroO: "",
  destino: "",
  planoD: "",
  centroD: "",
  valor: "",
  forma: "",
  venc: hoje(),
  comp: hoje(),
  desc: "Transferência entre contas",
  obs: "",
});

/** Campos que vivem na seção recolhível no celular: erro do servidor abre a seção automaticamente. */
export const CAMPOS_TRANSF_EXTRAS = new Set([
  "plano_conta_id",
  "destino_plano_conta_id",
  "pessoa_id",
  "destino_pessoa_id",
  "competencia",
  "observacao",
]);

export type ResumoTransferencia = {
  origem?: { nome: string; atual: number; depois: number };
  destino?: { nome: string; atual: number; depois: number };
  valor: number;
};

/** Calcula os saldos atual e resultante de origem e destino para a prévia e confirmação. */
export function calcularResumoTransferencia(
  contas: readonly Schemas["ContaBancaria"][],
  origemId: string,
  destinoId: string,
  valorTexto: string,
): ResumoTransferencia {
  const valor = Math.max(0, parseNum(valorTexto));
  const cO = contas.find((c) => c.id === origemId);
  const cD = contas.find((c) => c.id === destinoId);
  return {
    origem: cO ? { nome: cO.nome, atual: parseNum(cO.saldo), depois: parseNum(cO.saldo) - valor } : undefined,
    destino: cD ? { nome: cD.nome, atual: parseNum(cD.saldo), depois: parseNum(cD.saldo) + valor } : undefined,
    valor,
  };
}

export function useTransferencia(opcoes?: { protegido?: boolean; confirmarAntes?: boolean; aoErro?: (erros: Record<string, string>) => void }) {
  const protegido = !!opcoes?.protegido;
  const confirmarAntes = !!opcoes?.confirmarAntes;
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const { confirm, node } = useConfirm();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const contas = useFinContas();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const formas = useFinFormas();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const plano = useFinPlano();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const centros = useCentros();
  const [f, setF] = useEstadoDaTela<EstadoTransf>("fin-transf:form", transfVazia);
  const [entO, setEntO] = useEstadoDaTela<EntidadeTransf>("fin-transf:entO", SEM_ENTIDADE_TRANSF);
  const [entD, setEntD] = useEstadoDaTela<EntidadeTransf>("fin-transf:entD", SEM_ENTIDADE_TRANSF);
  const [erros, setErros] = useErrosDaTela("fin-transf");
  const irParaErro = useIrParaErro();
  const intencao = useIntencaoDaTela("fin-transferencia");
  const set = (k: keyof EstadoTransf, v: string) => setF((x) => ({ ...x, [k]: v }));
  const lojaId = me.data?.loja_atual?.id;
  const contasLoja = (contas.data?.items ?? []).filter((c) => c.ativo && (!lojaId || c.loja_ids.includes(lojaId)));
  const formasOk = (formas.data ?? []).filter((x) => x.ativo && x.disponivel_em === "pagar_receber");
  // erro-silencioso: devolvida ao chamador; exibida no CorpoDaLista
  const lista = useQuery({ queryKey: ["fin-transferencias"], queryFn: () => api.call(api.client.GET("/financeiro/transferencias", { params: { query: {} } })) });
  const planosPag = (plano.data ?? []).filter((p) => p.nivel === 3 && p.movimentacao === "pagamento" && p.ativo);
  const planosRec = (plano.data ?? []).filter((p) => p.nivel === 3 && p.movimentacao === "recebimento" && p.ativo);
  const resumo = calcularResumoTransferencia(contasLoja, f.origem, f.destino, f.valor);

  const enviarSalvar = useAcaoUnicaDaTela("fin-transf:salvar", async (): Promise<void> => {
    setErros({});
    const body: Schemas["TransferenciaContasInput"] = {
      conta_origem_id: f.origem,
      plano_origem_id: f.planoO || undefined,
      centro_origem_id: f.centroO || undefined,
      pessoa_origem_id: entO.sel?.id,
      conta_destino_id: f.destino,
      plano_destino_id: f.planoD || undefined,
      centro_destino_id: f.centroD || undefined,
      pessoa_destino_id: entD.sel?.id,
      valor: f.valor,
      forma_pagamento_id: f.forma || formasOk[0]?.id || "",
      vencimento: f.venc,
      competencia: f.comp,
      descricao: f.desc,
      observacao: f.obs || undefined,
    };
    try {
      await intencao(body, (chave) => api.call(api.client.POST("/financeiro/transferencias", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      toast("Transferência realizada: dois lançamentos quitados");
      setF(transfVazia());
      setEntO(SEM_ENTIDADE_TRANSF);
      setEntD(SEM_ENTIDADE_TRANSF);
      qc.invalidateQueries({ queryKey: ["fin-transferencias"] });
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
      qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
    } catch (e) {
      const campos = errosDe(e);
      setErros(campos);
      opcoes?.aoErro?.(campos);
      irParaErro();
    }
  });

  const salvar = async (): Promise<void> => {
    if (enviarSalvar.ocupado) return;
    if (confirmarAntes && resumo.origem && resumo.destino && f.origem !== f.destino && resumo.valor > 0) {
      const ok = await confirm(
        "Confirmar transferência?",
        `De ${resumo.origem.nome} (saldo resultante ${brl(resumo.origem.depois)}) para ${resumo.destino.nome} (saldo resultante ${brl(resumo.destino.depois)}) no valor de ${brl(resumo.valor)}.`,
        "Transferir",
        false,
        "Cancelar",
        protegido,
      );
      if (!ok) return;
    }
    await enviarSalvar.executar();
  };

  const enviarDesfazer = useAcaoUnicaDaTela("fin-transf:desfazer", async (id: string, aoConcluir?: () => void): Promise<void> => {
    try {
      await api.call(api.client.DELETE("/financeiro/transferencias/{id}", { params: { path: { id } } }));
      toast("Transferência desfeita");
      qc.invalidateQueries({ queryKey: ["fin-transferencias"] });
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      aoConcluir?.();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const desfazer = async (id: string, aoConcluir?: () => void): Promise<void> => {
    if (enviarDesfazer.ocupado) return;
    const ok = await confirm(
      "Desfazer a transferência?",
      "Os dois lançamentos são estornados e excluídos; o valor retorna à conta de origem.",
      "Desfazer",
      true,
      "Cancelar",
      protegido,
    );
    if (!ok) return;
    await enviarDesfazer.executar(id, aoConcluir);
  };

  const semRede = !lista.data && lista.isPaused && !lista.isError;

  return {
    can,
    contas,
    formas,
    plano,
    centros,
    f,
    set,
    entO,
    setEntO,
    entD,
    setEntD,
    erros,
    contasLoja,
    formasOk,
    lista,
    planosPag,
    planosRec,
    resumo,
    podeTransferir: can("financeiro.pagar.criar") && can("financeiro.receber.criar") && can("financeiro.baixar"),
    podeDesfazer: can("financeiro.pagar.excluir") && can("financeiro.receber.excluir") && can("financeiro.baixar"),
    salvar,
    salvando: enviarSalvar.ocupado,
    desfazer,
    desfazendo: enviarDesfazer.ocupado,
    semRede,
    confirmNode: node,
  };
}
