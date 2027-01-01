// Regras e ganchos compartilhados dos cartões de crédito da empresa (computador, tablet e celular).
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { msgErro } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { useCentros } from "../../lib/listas-apoio";
import { api, useCan } from "../../lib/session";
import type { Tom } from "../../ui/celular/Linha";
import { useConfirm, useToast } from "../../ui/ui";
import { errosDe, hoje, useFinContas, useFinPlano } from "./comum";
import { useCampoDaTela, useErrosDaTela } from "./formulario-da-tela";

export type Cartao = Schemas["CartaoEmpresa"];
export type Fatura = Schemas["FaturaCartao"];
export type FaturaItem = Schemas["FaturaCartaoItem"];

export const STATUS_FATURA: Record<string, { rotulo: string; cor: string; tom: Tom }> = {
  aberta: { rotulo: "Aberta", cor: "roxo", tom: "info" },
  fechada: { rotulo: "Fechada", cor: "amarelo", tom: "aviso" },
  paga: { rotulo: "Paga", cor: "verde", tom: "sucesso" },
};

export const mesDaRef = (ref: string) => `${ref.slice(5, 7)}/${ref.slice(0, 4)}`;

export function useCartoes() {
  const can = useCan();
  const qc = useQueryClient();
  // erro-silencioso: devolvida ao chamador; exibida em CorpoDaLista
  const cartoes = useQuery({ queryKey: ["fin-cartoes"], queryFn: () => api.call(api.client.GET("/financeiro/cartoes")) });
  const [filtro, setFiltro] = useEstadoDaTela("fin-cartoes:filtro", "");
  // erro-silencioso: devolvida ao chamador; exibida em CorpoDaLista
  const faturas = useQuery({
    queryKey: ["fin-faturas", filtro],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/faturas", { params: { query: { cartao_id: filtro || undefined } } })),
  });
  const semRedeCartoes = !cartoes.data && cartoes.isPaused && !cartoes.isError;
  const semRedeFaturas = !faturas.data && faturas.isPaused && !faturas.isError;
  const [editar, setEditar] = useEstadoDaTela<Cartao | "novo" | null>("fin-cartoes:editar", null);
  const [compra, setCompra] = useEstadoDaTela<Cartao | null>("fin-cartoes:compra", null);
  const [fatura, setFatura] = useEstadoDaTela<string | null>("fin-cartoes:fatura", null);

  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["fin-cartoes"] });
    qc.invalidateQueries({ queryKey: ["fin-faturas"] });
    qc.invalidateQueries({ queryKey: ["fin-fatura"] });
    qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
  };

  return {
    can,
    cartoes,
    faturas,
    filtro,
    setFiltro,
    editar,
    setEditar,
    compra,
    setCompra,
    fatura,
    setFatura,
    recarregar,
    lista: cartoes.data ?? [],
    itensFaturas: faturas.data?.items ?? [],
    semRedeCartoes,
    semRedeFaturas,
  };
}

export function useCartaoForm(inicial: Cartao | null, onSaved: () => void, onClose: () => void) {
  const toast = useToast();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const contas = useFinContas();
  const chave = `fin-cartoes:form-cartao:${inicial?.id ?? "novo"}`;
  const [f, setF, limparF, sujo] = useCampoDaTela(chave, () => ({
    nome: inicial?.nome ?? "",
    fecha: String(inicial?.dia_fechamento ?? ""),
    vence: String(inicial?.dia_vencimento ?? ""),
    limite: inicial && Number(inicial.limite) > 0 ? inicial.limite : "",
    conta: inicial?.conta_pagamento_id ?? "",
    ativo: inicial?.ativo ?? true,
  }));
  const [erros, setErros, limparErros] = useErrosDaTela(chave);
  const limpar = () => {
    limparF();
    limparErros();
  };
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const set = (k: keyof typeof f, v: string | boolean) => setF((x) => ({ ...x, [k]: v }));

  const salvar = async () => {
    setErros({});
    const body: Schemas["CartaoEmpresaInput"] = {
      nome: f.nome,
      dia_fechamento: Number(f.fecha),
      dia_vencimento: Number(f.vence),
      limite: f.limite || undefined,
      conta_pagamento_id: f.conta || undefined,
      ativo: f.ativo,
      versao: inicial?.atualizado_em,
    };
    try {
      if (inicial) await api.call(api.client.PUT("/financeiro/cartoes/{id}", { params: { path: { id: inicial.id } }, body }));
      else await api.call(api.client.POST("/financeiro/cartoes", { body }));
      toast(inicial ? "Cartão atualizado" : "Cartão cadastrado");
      limpar();
      onSaved();
    } catch (e) {
      setErros(errosDe(e));
      irParaErro();
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela(`fin-cartoes:cartao:${inicial?.id ?? "novo"}`, salvar);
  return { contas, f, set, erros, executar, ocupado, sujo, fechar: () => (limpar(), onClose()) };
}

export function useCompraCartaoForm(cartao: Cartao, onSaved: () => void, onClose: () => void) {
  const toast = useToast();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const plano = useFinPlano();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const centros = useCentros();
  const chave = `fin-cartoes:form-compra:${cartao.id}`;
  const [f, setF, limparF, sujo] = useCampoDaTela(chave, () => ({ data: hoje(), descricao: "", valor: "", plano: "", centro: "", parcelas: "1" }));
  const [erros, setErros, limparErros] = useErrosDaTela(chave);
  const intencao = useIntencaoDaTela(`fin-cartoes:compra:${cartao.id}`);
  const limpar = () => {
    limparF();
    limparErros();
    intencao.limpar();
  };
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));

  const salvar = async () => {
    setErros({});
    const body: Schemas["CompraCartaoInput"] = {
      data: f.data,
      descricao: f.descricao,
      valor: f.valor,
      plano_conta_id: f.plano,
      centro_custo_id: f.centro || undefined,
      parcelas: Number(f.parcelas) || 1,
    };
    try {
      await intencao({ cartao_id: cartao.id, body }, (chave) =>
        api.call(api.client.POST("/financeiro/cartoes/{id}/itens", { params: { path: { id: cartao.id }, header: cabecalhoIdempotencia(chave) }, body })),
      );
      toast("Compra lançada na fatura");
      limpar();
      onSaved();
    } catch (e) {
      setErros(errosDe(e));
      irParaErro();
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela(`fin-cartoes:compra:${cartao.id}`, salvar);
  return { plano, centros, f, set, erros, executar, ocupado, sujo, fechar: () => (limpar(), onClose()) };
}

export function useFaturaDetalhe(id: string, onChanged: () => void, protegido = false) {
  const can = useCan();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const contas = useFinContas();
  // erro-silencioso: devolvida ao chamador; exibida no ErroCarregar
  const q = useQuery({
    queryKey: ["fin-fatura", id],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/faturas/{id}", { params: { path: { id } } })),
    networkMode: "always",
  });
  // erro-silencioso: só sugere a conta que paga a fatura; sem ela a pessoa escolhe a conta na hora de pagar
  const cartoes = useQuery({ queryKey: ["fin-cartoes"], queryFn: () => api.call(api.client.GET("/financeiro/cartoes")) });
  const [pagando, setPagando] = useEstadoDaTela(`fin-cartoes:pagando:${id}`, false);
  const [estornar, setEstornar] = useEstadoDaTela<FaturaItem | null>(`fin-cartoes:estornar:${id}`, null);
  const [editar, setEditar] = useEstadoDaTela<FaturaItem | null>(`fin-cartoes:editar-item:${id}`, null);
  const [pg, setPg] = useEstadoDaTela(`fin-cartoes:pg:${id}`, () => ({ conta: "", data: hoje() }));
  const [erros, setErros, limparErros] = useErrosDaTela(`fin-cartoes:pagar:${id}`);
  const limpar = () => {
    setPagando(false);
    setEstornar(null);
    setEditar(null);
    setPg({ conta: "", data: hoje() });
    limparErros();
  };
  useReiniciarNaTela(`fin-cartoes:fatura:${id}`, id, limpar);
  const f: Fatura | undefined = q.data;
  const itensDaFatura = f?.itens ?? [];
  const sugerida = cartoes.data?.find((c) => c.id === f?.cartao_id)?.conta_pagamento_id ?? "";
  const depois = () => {
    q.refetch();
    onChanged();
  };

  const agir = async (acao: "fechar" | "reabrir") => {
    try {
      await api.call(api.client.POST(acao === "fechar" ? "/financeiro/cartoes/faturas/{id}/fechar" : "/financeiro/cartoes/faturas/{id}/reabrir", { params: { path: { id } } }));
      toast(acao === "fechar" ? "Fatura fechada: conta a pagar gerada" : "Fatura reaberta");
      depois();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const pagar = async () => {
    setErros({});
    try {
      await api.call(api.client.POST("/financeiro/cartoes/faturas/{id}/pagar", { params: { path: { id } }, body: { data: pg.data, conta_bancaria_id: pg.conta || sugerida || undefined } }));
      toast("Fatura paga");
      setPagando(false);
      depois();
    } catch (e) {
      setErros(errosDe(e));
    }
  };
  const enviarExcluir = useAcaoUnicaDaTela(`fin-cartoes:excluir-item:${id}`, async (it: FaturaItem) => {
    try {
      await api.call(api.client.DELETE("/financeiro/cartoes/itens/{id}", { params: { path: { id: it.id } } }));
      toast("Item excluído");
      depois();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });
  const excluir = async (it: FaturaItem) => {
    if (enviarExcluir.ocupado) return;
    const msg = it.parcelas > 1 ? "O parcelamento inteiro (todas as parcelas) é removido das faturas." : "O item é removido da fatura.";
    if (!(await confirm("Excluir o item?", msg, "Excluir", true, "Cancelar", protegido))) return;
    await enviarExcluir.executar(it);
  };

  const { executar: executarAgir, ocupado: agindo } = useAcaoUnicaDaTela(`fin-cartoes:agir:${id}`, agir);
  const { executar: executarPagar, ocupado: pagandoAgora } = useAcaoUnicaDaTela(`fin-cartoes:pagar:${id}`, pagar);

  return {
    can,
    contas,
    q,
    f,
    itensDaFatura,
    sugerida,
    depois,
    pagando,
    setPagando,
    estornar,
    setEstornar,
    editar,
    setEditar,
    pg,
    setPg,
    erros,
    /** Ao fechar a janela: a abertura seguinte da mesma fatura não traz o pagamento aberto nem a data antiga. */
    limpar,
    executarAgir,
    agindo,
    executarPagar,
    pagandoAgora,
    excluir,
    excluindo: enviarExcluir.ocupado,
    confirmNode: node,
  };
}

export function useEstornoItemForm(item: FaturaItem, onSaved: () => void, onClose: () => void) {
  const toast = useToast();
  const chave = `fin-cartoes:form-estorno:${item.id}`;
  const [f, setF, limparF, sujo] = useCampoDaTela(chave, () => ({ data: hoje(), valor: item.restante }));
  const [erros, setErros, limparErros] = useErrosDaTela(chave);
  const intencao = useIntencaoDaTela(`fin-cartoes:estorno:${item.id}`);
  const limpar = () => {
    limparF();
    limparErros();
    intencao.limpar();
  };
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const salvar = async () => {
    setErros({});
    const body: Schemas["EstornoCartaoInput"] = { data: f.data, valor: f.valor };
    try {
      await intencao({ item_id: item.id, body }, (chave) =>
        api.call(api.client.POST("/financeiro/cartoes/itens/{id}/estorno", { params: { path: { id: item.id }, header: cabecalhoIdempotencia(chave) }, body })),
      );
      toast("Estorno lançado");
      limpar();
      onSaved();
    } catch (e) {
      setErros(errosDe(e));
      irParaErro();
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela(`fin-cartoes:estorno:${item.id}`, salvar);
  return { f, setF, erros, executar, ocupado, sujo, fechar: () => (limpar(), onClose()) };
}

export function useEditarItemForm(item: FaturaItem, onSaved: () => void, onClose: () => void) {
  const toast = useToast();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const plano = useFinPlano();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const centros = useCentros();
  const chave = `fin-cartoes:form-item:${item.id}`;
  const [f, setF, limparF, sujo] = useCampoDaTela(chave, () => ({ descricao: item.descricao, plano: item.plano_conta_id, centro: item.centro_custo_id ?? "" }));
  const [erros, setErros, limparErros] = useErrosDaTela(chave);
  const limpar = () => {
    limparF();
    limparErros();
  };
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const salvar = async () => {
    setErros({});
    try {
      await api.call(api.client.PUT("/financeiro/cartoes/itens/{id}", { params: { path: { id: item.id } }, body: { descricao: f.descricao, plano_conta_id: f.plano, centro_custo_id: f.centro || undefined } }));
      toast("Item atualizado");
      limpar();
      onSaved();
    } catch (e) {
      setErros(errosDe(e));
      irParaErro();
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela(`fin-cartoes:editar-item:${item.id}`, salvar);
  return { plano, centros, f, setF, erros, executar, ocupado, sujo, fechar: () => (limpar(), onClose()) };
}
