// Regras das transferências entre lojas, as mesmas no computador e no celular (CEL-12). O estado mora no `EstadoDaTela`
// para sobreviver à troca de vista (aparelho girado, janela estreitada).
import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect } from "react";
import { imprimirDocumento } from "../../lib/documentos";
import { erroDoDetalhe } from "../../ui/ErroCarregar";
import { msgCampos, msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { useLojas } from "../../lib/listas-apoio";
import { parseNum, virgula } from "../../lib/numeros";
import { api, useMe } from "../../lib/session";
import { useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { corpoLinhasQtd, custoDoItem, type LinhaQtd, type Periodo } from "./comum";

// EST-02: situação da transferência em dois passos (a «concluida», das instantâneas, não ganha selo no computador)
export const SITUACAO_TRANSFERENCIA: Record<string, string> = { em_transito: "Em trânsito", recebida: "Recebida", recebida_com_divergencia: "Recebida com divergência", cancelada: "Cancelada" };

export type LinhaTransferencia = LinhaQtd & { saldoDestino: string; lojas: { loja_id: string; atual?: string }[] };

type FiltrosTransferencia = { origem: string; destino: string; codigo: string };
type Conferencia = Record<number, { qtd: string; motivo: string }>;

/** Filtros, detalhe, recebimento, cancelamento e NF-e da lista. `protegido`: a confirmação espera o toque assentar (celular). */
export function useTransferencias(inicial: { periodo: () => Periodo; filtros: () => FiltrosTransferencia; aberto: () => string | null; protegido: boolean }) {
  const nav = useNavigate();
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node: confirmNode } = useConfirm();
  const [periodo, setPeriodo] = useEstadoDaTela<Periodo>("transferencias:periodo", inicial.periodo);
  const [f, setF] = useEstadoDaTela<FiltrosTransferencia>("transferencias:filtros", inicial.filtros);
  const [aberto, setAberto] = useEstadoDaTela<string | null>("transferencias:aberto", inicial.aberto);
  const [recebendo, setRecebendo] = useEstadoDaTela("transferencias:recebendo", false);
  const [conf, setConf] = useEstadoDaTela<Conferencia>("transferencias:conferencia", {});
  const [falta, setFalta] = useEstadoDaTela<"perda" | "devolver_origem">("transferencias:falta", "perda");
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("transferencias:erros", {});
  const det = useQuery({ queryKey: ["transferencia", aberto], enabled: !!aberto, queryFn: () => api.call(api.client.GET("/transferencias/{id}", { params: { path: { id: aberto! } } })) });

  const fechar = () => {
    setAberto(null);
    setRecebendo(false);
    setConf({});
    setErros({});
  };
  const atualizar = () => {
    void qc.invalidateQueries({ queryKey: ["transferencias"] });
    void qc.invalidateQueries({ queryKey: ["transferencias-cel"] });
    void qc.invalidateQueries({ queryKey: ["transferencia"] });
    void qc.invalidateQueries({ queryKey: ["posicao"] });
    void qc.invalidateQueries({ queryKey: ["movimentacoes-estoque-cel"] });
  };

  const { executar: gerarNFe, ocupado: gerandoNFe } = useAcaoUnicaDaTela("transferencia-nfe", async (id: string) => {
    try {
      const n = await api.call(api.client.POST("/fiscal/nfe/de-transferencia", { body: { transferencia_id: id } }));
      toast(`Rascunho da NF-e nº ${n.numero} criado`);
      void nav({ to: "/fiscal/nfe/$id/editar", params: { id: n.id } });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a NF-e."), "erro");
    }
  });

  const { executar: receber, ocupado: recebendoAgora } = useAcaoUnicaDaTela("transferencia-receber", async (id: string, itens: { ordem?: number; quantidade: string }[]) => {
    setErros({});
    const enviados = itens.flatMap((it) => {
      const c = conf[it.ordem ?? 0];
      return c && c.qtd !== "" && parseNum(c.qtd) !== parseNum(it.quantidade) ? [{ ordem: it.ordem ?? 0, qtd_recebida: c.qtd, motivo: c.motivo }] : [];
    });
    try {
      const t = await api.call(api.client.POST("/transferencias/{id}/receber", { params: { path: { id } }, body: { resolucao_falta: falta, itens: enviados } }));
      toast(`Transferência nº ${t.numero} recebida`);
      setRecebendo(false);
      setConf({});
      atualizar();
    } catch (e) {
      if (e instanceof ApiError) {
        // o servidor numera pela posição no que foi enviado (só as linhas com diferença): o erro passa a apontar a linha pela ordem
        setErros(Object.fromEntries(Object.entries(e.fields).map(([k, v]) => [k.replace(/^itens\.(\d+)\./, (_, n) => `ordem.${enviados[Number(n)]?.ordem}.`), v])));
        toast(msgCampos(e), "erro");
      } else toast("Não foi possível receber agora.", "erro");
    }
  });

  const [cancelandoAgora, setCancelandoAgora] = useEstadoDaTela("transferencias:cancelando", false);
  const { executar: cancelar } = useAcaoUnica(async (id: string) => {
    if (!(await confirm("Cancelar a transferência?", "A mercadoria em trânsito volta ao estoque da loja de origem.", "Cancelar transferência", true, undefined, inicial.protegido))) return;
    setCancelandoAgora(true);
    try {
      const t = await api.call(api.client.POST("/transferencias/{id}/cancelar", { params: { path: { id } } }));
      toast(`Transferência nº ${t.numero} cancelada: o estoque voltou para a origem`);
      atualizar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível cancelar agora."), "erro");
    } finally {
      setCancelandoAgora(false);
    }
  });

  return {
    periodo, setPeriodo, f, setF, aberto, setAberto, det, falhaDetalhe: erroDoDetalhe(det), fechar,
    recebendo, setRecebendo, conf, setConf, falta, setFalta, erros,
    gerarNFe, gerandoNFe, receber, recebendoAgora, cancelar, cancelandoAgora,
    ocupado: recebendoAgora || cancelandoAgora, confirmNode,
  };
}

/**
 * Formulário de nova transferência. `qtdNova` é a quantidade de um produto recém-incluído: vazia no computador (a pessoa
 * digita na tabela) e «1» no celular (o controle «− Q +» parte de uma unidade).
 */
export function useTransferenciaForm(qtdNova: "" | "1") {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  // erro-silencioso: erro exibido via ErroApoio em Transferencias.tsx e celular/TransferenciaFormCelular.tsx
  const lojas = useLojas();
  const [origem, setOrigem] = useEstadoDaTela("transferencia:origem", "");
  const [destino, setDestino] = useEstadoDaTela("transferencia:destino", "");
  const [linhas, setLinhas] = useEstadoDaTela<LinhaTransferencia[]>("transferencia:linhas", []);
  const [obs, setObs] = useEstadoDaTela("transferencia:obs", "");
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("transferencia:erros", {});
  const intencao = useIntencaoDaTela("transferencia");
  // ROB-56: sujo = alguém digitou/trocou a loja (onInput da tela) ou já há produto na lista; as lojas padrão não contam
  const [tocou, setTocou] = useEstadoDaTela("transferencia:tocou", false);
  const [salvo, setSalvo] = useEstadoDaTela("transferencia:salvo", false); // gravado: nenhuma vista pergunta ao sair (as linhas ficam para a impressão)
  useEffect(() => {
    if (!origem && me.data?.loja_atual?.id) setOrigem(me.data.loja_atual.id);
  }, [me.data, origem, setOrigem]);
  useEffect(() => {
    if (!destino && lojas.data && origem) setDestino(lojas.data.find((l) => l.id !== origem)?.id ?? "");
  }, [lojas.data, origem, destino, setDestino]);
  // os lotes escolhidos valem para a loja de origem: trocar a origem desfaz a escolha (trocar de vista não)
  useReiniciarNaTela("transferencia-origem", origem, () => {
    setLinhas((ls) => (ls.some((l) => l.lotes_saida?.length) ? ls.map((l) => ({ ...l, lotes_saida: undefined })) : ls));
  });
  // saldos acompanham a troca de lojas
  const comSaldos = linhas.map((l) => ({ ...l, saldo: l.lojas.find((x) => x.loja_id === origem)?.atual ?? "0", saldoDestino: l.lojas.find((x) => x.loja_id === destino)?.atual ?? "0" }));

  const adicionar = async (id: string) => {
    if (linhas.some((l) => l.item_id === id)) {
      setLinhas((ls) => ls.map((l) => (l.item_id === id ? { ...l, quantidade: virgula(String((parseNum(l.quantidade) || 0) + 1)), lotes_saida: undefined } : l)));
      return;
    }
    const p = await custoDoItem(id, "transferencia");
    if (p.possui_variacoes) return toast("Selecione a variação do produto.", "erro");
    setLinhas((ls) => [...ls, { item_id: p.id, foto_id: p.foto_id, nome: p.nome, codigo: p.codigo, unidade: p.unidade_sigla, saldo: "0", saldoDestino: "0", quantidade: qtdNova, custo: p.custo_final ?? "", lojas: p.lojas, controla_lote: p.controla_lote }]);
  };
  const total = comSaldos.reduce((s, l) => s + (parseNum(l.quantidade) || 0) * (parseNum(l.custo) || 0), 0);
  const unidades = comSaldos.reduce((s, l) => s + (parseNum(l.quantidade) || 0), 0);

  /** `depois` roda ao terminar, com ou sem erro (o celular fecha a folha de confirmação). */
  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela("transferencia", async (imprimir: boolean, depois?: () => void) => {
    setErros({});
    try {
      const body = { loja_origem_id: origem, loja_destino_id: destino, observacoes: obs, itens: corpoLinhasQtd(linhas, "saida") };
      const t = await intencao(body, (chave) => api.call(api.client.POST("/transferencias", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      void qc.invalidateQueries({ queryKey: ["transferencias"] });
      void qc.invalidateQueries({ queryKey: ["transferencias-cel"] });
      void qc.invalidateQueries({ queryKey: ["posicao"] });
      void qc.invalidateQueries({ queryKey: ["movimentacoes-estoque-cel"] });
      toast(`Transferência nº ${t.numero} salva`);
      depois?.();
      setSalvo(true);
      // quem salvou pode ter sido a vista anterior: a guarda da vista atual não deve perguntar.
      // Se a pessoa já saiu do formulário, vale a guarda da tela em que ela está.
      const sair = () => void nav({ to: "/estoque/transferencias", ignoreBlocker: window.location.pathname === "/estoque/transferencias/nova" });
      if (imprimir) imprimirDocumento(undefined, sair);
      else sair();
    } catch (e) {
      depois?.();
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro");
      } else toast("Não foi possível salvar agora.", "erro");
    }
  });

  return { me, lojas, sujo: !salvo && (tocou || linhas.length > 0), setTocou, origem, setOrigem, destino, setDestino, linhas, setLinhas, comSaldos, obs, setObs, erros, adicionar, total, unidades, salvar, salvando };
}
