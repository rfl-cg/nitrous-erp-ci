// Regras e ganchos compartilhados da página de detalhes de uma conta a pagar ou a receber (computador, tablet e celular).
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { imprimirDocumento } from "../../lib/documentos";
import { msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { avisoPopupBloqueado } from "../../lib/format";
import { parseNum } from "../../lib/numeros";
import { api, useCan, usePodeImprimir } from "../../lib/session";
import { useSituacaoDaAlcada } from "../../ui/AprovacaoCaixa";
import { erroDoDetalhe } from "../../ui/ErroCarregar";
import { useMencoes } from "../../ui/Mencionar";
import { useConfirm, useToast } from "../../ui/ui";
import { useAgendarRegistro } from "../agenda/AgendarRetorno";
import { useSaldoAdiantamento } from "./AbaterAdiantamento";
import { ROTA, type Tipo } from "./comum";

export type AbaVer = "baixas" | "cobranca" | "anotacoes" | "eventos" | "anexos" | "envios";

export const DOC_ENVIO: Record<string, string> = {
  recibo: "Recibo",
  fatura: "Fatura",
  boleto: "Boleto",
  pix: "Pix",
  link_pagamento: "Link de pagamento",
};

export const CANAL_ENVIO: Record<string, string> = { email: "E-mail", link: "Link" };

export const NOME_ORIGEM = (tipo: Tipo, origem: string) =>
  ({
    manual: "Lançamento manual",
    venda: "Venda",
    compra: "Compra",
    transferencia: "Transferência entre contas",
    conta_fixa: "Conta fixa",
    nota: "Nota fiscal",
    nfse_recebida: "NFS-e recebida",
    devolucao: "Devolução",
    devolucao_compra: "Devolução ao fornecedor",
    antecipacao_parcial: "ICMS antecipação parcial",
    adiantamento: tipo === "receber" ? "Adiantamento do cliente" : "Adiantamento a fornecedor",
    fatura_cartao: "Fatura de cartão",
  })[origem] ?? origem;

export type ConsultasAbertas = {
  eventos: boolean;
  envios: boolean;
  anotacoes: boolean;
};

/** Estado e ações compartilhados de `LancamentoVer` e `LancamentoVerCelular`. */
export function useLancamentoVer(tipo: Tipo, id: string, abertas: ConsultasAbertas, protegido = false) {
  const can = useCan();
  const podeImp = usePodeImprimir();
  const qc = useQueryClient();
  const toast = useToast();
  const nav = useNavigate();
  const { confirm, node } = useConfirm();
  const prefixo = `fin-ver:${tipo}:${id}`;
  const [baixar, setBaixar] = useEstadoDaTela(`${prefixo}:baixar`, false);
  const [abater, setAbater] = useEstadoDaTela(`${prefixo}:abater`, false);
  const [pix, setPix] = useEstadoDaTela(`${prefixo}:pix`, false);
  const [boleto, setBoleto] = useEstadoDaTela(`${prefixo}:boleto`, false);
  const [dup, setDup] = useEstadoDaTela(`${prefixo}:dup`, false);
  const [enviarDoc, setEnviarDoc] = useEstadoDaTela<"recibo" | "fatura" | null>(`${prefixo}:enviarDoc`, null);
  const [nota, setNota] = useEstadoDaTela(`${prefixo}:nota`, "");
  const ag = useAgendarRegistro("lancamento", id);
  const base = ROTA[tipo] as "/financeiro/contas-a-pagar";

  // erro-silencioso: devolvida ao chamador; LancamentoVer e LancamentoVerCelular exibem ErroCarregar
  const q = useQuery({
    queryKey: [tipo, "detalhe", id],
    queryFn: () => api.call(api.client.GET(`${base}/{id}` as "/financeiro/contas-a-pagar/{id}", { params: { path: { id } } })),
  });
  // erro-silencioso: devolvida ao chamador; exibida na aba/seção Eventos
  const eventos = useQuery({
    queryKey: [tipo, "eventos", id],
    enabled: abertas.eventos,
    queryFn: () => api.call(api.client.GET(`${base}/{id}/eventos` as "/financeiro/contas-a-pagar/{id}/eventos", { params: { path: { id } } })),
  });
  // erro-silencioso: devolvida ao chamador; exibida na aba/seção Envios
  const envios = useQuery({
    queryKey: [tipo, "envios", id],
    enabled: abertas.envios,
    queryFn: () => api.call(api.client.GET(`${base}/{id}/envios` as "/financeiro/contas-a-pagar/{id}/envios", { params: { path: { id } } })),
  });
  // erro-silencioso: devolvida ao chamador; exibida na aba/seção Anotações
  const notas = useQuery({
    queryKey: [tipo, "notas", id],
    enabled: abertas.anotacoes,
    queryFn: () => api.call(api.client.GET(`${base}/{id}/anotacoes` as "/financeiro/contas-a-pagar/{id}/anotacoes", { params: { path: { id } } })),
  });
  const mencoes = useMencoes("lancamento", id, abertas.anotacoes);
  const l: Schemas["Lancamento"] | undefined = q.data;
  // erro-silencioso: devolvida ao chamador; ErroSaldoAdiantamento exibe a falha nas duas vistas
  const adiant = useSaldoAdiantamento(
    l?.pessoa_id || undefined,
    tipo === "pagar" && l?.entidade_tipo === "fornecedor" && can("financeiro.baixar") && !!l && l.origem !== "adiantamento" && l.status !== "confirmado" && l.status !== "cancelado",
  );
  // erro-silencioso: devolvida ao chamador; AprovacaoCaixa exibe ErroCarregar nas duas vistas
  const alcada = useSituacaoDaAlcada("pagamento", id);

  const recarregar = () => {
    qc.invalidateQueries({ queryKey: [tipo] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
  };

  const rotulo = tipo === "pagar" ? "pagamento" : "recebimento";
  const pago = l ? parseNum(l.valor_pago) : 0;
  const podeBaixar = !!l && can("financeiro.baixar") && l.status !== "confirmado" && l.status !== "cancelado" && l.origem !== "transferencia";
  const podeEstornar = !!l && can("financeiro.baixar") && pago > 0 && l.origem !== "transferencia" && l.origem !== "adiantamento";
  const editavel =
    !!l &&
    can(`financeiro.${tipo}.editar`) &&
    !l.travado &&
    l.status !== "cancelado" &&
    l.origem !== "transferencia" &&
    l.origem !== "nota" &&
    l.origem !== "nfse_recebida" &&
    l.origem !== "venda" &&
    l.origem !== "compra";
  const podePix = !!l && tipo === "receber" && can("financeiro.receber.ver") && ["em_aberto", "parcial", "atrasado"].includes(l.status);
  const podeBoleto = !!l && tipo === "receber" && can("financeiro.boletos.editar") && can("financeiro.receber.ver") && ["em_aberto", "parcial", "atrasado"].includes(l.status);
  const podeNfse = !!l && tipo === "receber" && l.status !== "cancelado" && can("fiscal.nfse.ver") && can("fiscal.nfse.emitir") && can("fiscal.nfse.criar") && can("financeiro.receber.ver");
  const podeImprimirBase = can(`financeiro.${tipo}.ver`) && podeImp(`financeiro.${tipo}`);
  const podeImprimirFatura = !!l && podeImprimirBase && tipo === "receber" && l.status !== "cancelado";
  const podeImprimirRecibo = !!l && podeImprimirBase && l.status === "confirmado";
  const podeEnviarFatura = !!l && can(`financeiro.${tipo}.editar`) && tipo === "receber" && l.status !== "cancelado";
  const podeEnviarRecibo = !!l && can(`financeiro.${tipo}.editar`) && l.status === "confirmado";
  const podeDuplicar = !!l && can(`financeiro.${tipo}.criar`) && l.origem !== "nota" && l.origem !== "nfse_recebida" && l.origem !== "venda" && l.origem !== "compra" && l.origem !== "transferencia";
  const podeCancelar = !!l && can(`financeiro.${tipo}.editar`) && l.status !== "cancelado" && pago === 0 && l.origem !== "transferencia";
  const podeExcluir = !!l && can(`financeiro.${tipo}.excluir`) && l.origem !== "transferencia";
  const podeAbater = podeBaixar && !!adiant.data && parseNum(adiant.data.saldo) > 0;
  const mostrarAlcada = !!l && tipo === "pagar" && l.status !== "confirmado" && l.status !== "cancelado" && l.origem !== "transferencia";

  const enviarEstornar = useAcaoUnicaDaTela(`${prefixo}:estornar`, async (baixaId?: string) => {
    try {
      await api.call(api.client.POST(`${base}/{id}/cancelar-confirmacao` as "/financeiro/contas-a-pagar/{id}/cancelar-confirmacao", { params: { path: { id } }, body: { baixa_id: baixaId } }));
      toast("Confirmação cancelada");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const estornar = async (baixaId?: string) => {
    if (enviarEstornar.ocupado) return;
    if (
      !(await confirm(
        "Cancelar a confirmação?",
        baixaId ? "Esta baixa será estornada e o valor retorna à conta." : "Todas as baixas serão estornadas e o lançamento volta a ficar em aberto.",
        "Cancelar confirmação",
        true,
        "Cancelar",
        protegido,
      ))
    )
      return;
    await enviarEstornar.executar(baixaId);
  };

  const enviarCancelar = useAcaoUnicaDaTela(`${prefixo}:cancelar`, async () => {
    try {
      await api.call(api.client.POST(`${base}/{id}/cancelar` as "/financeiro/contas-a-pagar/{id}/cancelar", { params: { path: { id } } }));
      toast("Lançamento cancelado");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const cancelar = async () => {
    if (enviarCancelar.ocupado) return;
    if (
      !(await confirm(
        `Cancelar o ${rotulo}?`,
        "O lançamento é removido dos totais, mas permanece no histórico.",
        `Cancelar ${rotulo}`,
        true,
        "Cancelar",
        protegido,
      ))
    )
      return;
    await enviarCancelar.executar();
  };

  const enviarExcluir = useAcaoUnicaDaTela(`${prefixo}:excluir`, async () => {
    try {
      await api.call(api.client.POST(`${base}/excluir` as "/financeiro/contas-a-pagar/excluir", { body: { ids: [id] } }));
      toast("Lançamento excluído");
      recarregar();
      void nav({ to: ROTA[tipo] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const excluir = async () => {
    if (enviarExcluir.ocupado) return;
    if (!(await confirm(`Excluir o ${rotulo}?`, "Esta ação não pode ser desfeita.", "Excluir", true, "Cancelar", protegido))) return;
    await enviarExcluir.executar();
  };

  const { executar: anotar, ocupado: anotando } = useAcaoUnicaDaTela(`${prefixo}:anotar`, async () => {
    if (!nota.trim()) return;
    try {
      await api.call(
        api.client.POST(`${base}/{id}/anotacoes` as "/financeiro/contas-a-pagar/{id}/anotacoes", {
          params: { path: { id } },
          body: { texto: nota, mencoes: mencoes.citados(nota).map((p) => p.id) },
        }),
      );
      setNota("");
      qc.invalidateQueries({ queryKey: [tipo, "notas", id] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const imprimir = (modelo: "recibo" | "fatura") => {
    imprimirDocumento(`/imprimir/${modelo}?tipo=${tipo}&id=${id}`, undefined, avisoPopupBloqueado(toast));
  };

  return {
    q,
    erroDetalhe: erroDoDetalhe(q),
    l,
    eventos,
    envios,
    notas,
    mencoes,
    adiant,
    alcada,
    ag,
    baixar,
    setBaixar,
    abater,
    setAbater,
    pix,
    setPix,
    boleto,
    setBoleto,
    dup,
    setDup,
    enviarDoc,
    setEnviarDoc,
    nota,
    setNota,
    recarregar,
    rotulo,
    pago,
    podeBaixar,
    podeEstornar,
    editavel,
    podePix,
    podeBoleto,
    podeNfse,
    podeImprimirFatura,
    podeImprimirRecibo,
    podeEnviarFatura,
    podeEnviarRecibo,
    podeDuplicar,
    podeCancelar,
    podeExcluir,
    podeAbater,
    mostrarAlcada,
    estornar,
    estornando: enviarEstornar.ocupado,
    cancelar,
    excluir,
    anotar,
    anotando,
    imprimir,
    node,
  };
}
