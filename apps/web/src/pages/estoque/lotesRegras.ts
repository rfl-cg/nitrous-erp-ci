// Regras da tela de lotes e validade, as mesmas no computador e no celular (CEL-12): filtros, janelas abertas, exportação
// e baixa como perda. O estado mora no `EstadoDaTela` para sobreviver à troca de vista (aparelho girado, janela estreitada).
import { type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { lerTodasAsPaginas, salvarCsv } from "../../lib/csv";
import { useDebouncedValor } from "../../lib/debounce";
import { msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencoesDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { parseNum, virgula } from "../../lib/numeros";
import { api, useMe } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { useExportarCsv } from "../../ui/useExportarCsv";
import { type LoteSaldo } from "./loteComum";

/** O que o endereço já traz filtrado (aviso do sino, atalhos). Quem abre a tela primeiro decide. */
export type InicioDosLotes = { loja: string; grupo: string; situacao: string; busca: string };

export function useLotes(inicial: () => InicioDosLotes) {
  const me = useMe();
  const [inicio] = useEstadoDaTela("lotes:inicio", inicial);
  const [prazo, setPrazo] = useEstadoDaTela("lotes:prazo", "60");
  const [lojaId, setLojaId] = useEstadoDaTela("lotes:loja", inicio.loja);
  const [grupoId, setGrupoId] = useEstadoDaTela("lotes:grupo", inicio.grupo);
  const [situacao, setSituacao] = useEstadoDaTela("lotes:situacao", inicio.situacao);
  const [busca, setBusca] = useEstadoDaTela("lotes:busca", inicio.busca);
  const [baixa, setBaixa] = useEstadoDaTela<LoteSaldo | null>("lotes:baixa", null);
  const [etiquetar, setEtiquetar] = useEstadoDaTela<LoteSaldo | null>("lotes:etiquetar", null);
  const [rastreio, setRastreio] = useEstadoDaTela<string | null>("lotes:rastreio", null); // LOT-02
  const [buscandoLote, setBuscandoLote] = useEstadoDaTela("lotes:buscando", false);
  const q = useDebouncedValor(busca.trim(), 250);
  const loja = lojaId || me.data?.loja_atual?.id || "";
  const query = {
    loja_id: loja || undefined,
    grupo_id: grupoId || undefined,
    q: q || undefined,
    situacao: (situacao || undefined) as "vencido" | undefined,
    prazo_dias: Number(prazo),
  };
  const filtrando = !!(situacao || grupoId || q) || prazo !== "-1";
  return {
    prazo, setPrazo, lojaId, setLojaId, grupoId, setGrupoId, situacao, setSituacao, busca, setBusca, q, loja, query, filtrando,
    baixa, setBaixa, etiquetar, setEtiquetar, rastreio, setRastreio, buscandoLote, setBuscandoLote,
  };
}

export function useExportarLotes(query: ReturnType<typeof useLotes>["query"], custos: boolean) {
  const toast = useToast();
  return useExportarCsv(async () => {
    const todos = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET("/lotes-estoque", { params: { query: { ...query, page, per_page } } })), { avisar: toast });
    const linhas = [["Lote", "Produto", "Código", "Validade", "Situação", "Saldo", ...(custos ? ["Valor"] : [])]].concat(
      todos.map((l: Schemas["LoteSaldo"]) => [l.codigo, l.item_nome, l.item_codigo, l.validade, l.situacao, l.saldo, ...(custos ? [l.valor] : [])]),
    );
    salvarCsv(linhas, "lotes-a-vencer.csv", { quebra: "\n" });
  }, "Não foi possível exportar os lotes.");
}

/** Baixa do lote como perda, com o motivo «Vencimento» da lista de motivos (OE-09) já escolhido. */
export function useDarBaixa(lote: LoteSaldo | null, aoFeito: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const intencaoDe = useIntencoesDaTela("lotes-baixa");
  const motivos = useQuery({ queryKey: ["motivos-perda-estoque"], queryFn: () => api.call(api.client.GET("/motivos-perda-estoque")), staleTime: 60_000, enabled: !!lote });
  const [motivo, setMotivo] = useEstadoDaTela("lotes:baixa-motivo", "");
  const [quantidade, setQuantidade] = useEstadoDaTela("lotes:baixa-quantidade", "");
  // Só ao abrir a baixa de um lote: girar o aparelho não repõe o saldo por cima do que foi digitado.
  useReiniciarNaTela("lotes-baixa", lote?.id, () => {
    if (lote) setQuantidade(virgula(String(parseNum(lote.saldo))));
  });
  useEffect(() => {
    const lista = motivos.data ?? [];
    if (lote && !motivo && lista.length) setMotivo((lista.find((m) => /vencimento/i.test(m.nome)) ?? lista[0])!.id);
  }, [lote, motivos.data, motivo, setMotivo]);
  const n = parseNum(quantidade) || 0;
  const valida = !!motivo && n > 0 && n <= parseNum(lote?.saldo ?? "0");
  const { executar: confirmar, ocupado: salvando } = useAcaoUnicaDaTela("lotes-baixa", async () => {
    if (!lote) return;
    try {
      const body = { motivo_id: motivo, observacoes: `Lote ${lote.codigo}`, itens: [{ item_id: lote.item_id, quantidade: String(n), lote_id: lote.id }] };
      await intencaoDe(lote.id)(body, (chave) => api.call(api.client.POST("/ajustes-estoque/perdas", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      aoFeito();
      toast("Baixa registrada como perda.");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível dar baixa agora."), "erro");
    } finally {
      // também no erro: a resposta pode ter se perdido depois de a baixa ser gravada, e a lista mostra o saldo do servidor
      for (const queryKey of [["lotes-vencer"], ["lotes-vencer-cel"], ["lotes-item"]]) void qc.invalidateQueries({ queryKey });
    }
  });
  // por que a baixa não pode ser registrada: o celular mostra o motivo junto do botão desabilitado
  const impedimento = motivos.isError ? "Motivos de perda indisponíveis" : !motivo ? "Selecione o motivo da perda" : !valida ? "Informe uma quantidade maior que zero, até o saldo do lote" : undefined;
  return { motivos, motivo, setMotivo, quantidade, setQuantidade, valida, impedimento, confirmar, salvando };
}
