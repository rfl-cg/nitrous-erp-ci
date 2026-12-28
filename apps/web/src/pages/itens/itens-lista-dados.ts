// Lógica compartilhada da lista de itens (computador, tablet e celular): filtros, leitura de endereço e ações em massa.
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { msgErroSimples } from "../../lib/erro";
import { doEndereco } from "../../lib/filtro-endereco";
import { api, useCan } from "../../lib/session";
import type { AcaoMassa } from "../../ui/BarraMassa";
import { useConfirm, useToast } from "../../ui/ui";
import { TIPOS, type TipoItemRota } from "./comum";

export type FiltrosItens = {
  q: string;
  ativo: string;
  grupo_id: string;
  loja_id: string;
  fornecedor_id: string;
  fornecedor_nome: string;
  tag_id: string;
  situacao_estoque: string;
  campo_extra_id: string;
  campo_extra_valor: string;
  campos_extras: string;
  localizacao: string;
  valor_de: string;
  valor_ate: string;
};

export const VAZIO_FILTROS_ITENS: FiltrosItens = {
  q: "",
  ativo: "",
  grupo_id: "",
  loja_id: "",
  fornecedor_id: "",
  fornecedor_nome: "",
  tag_id: "",
  situacao_estoque: "",
  campo_extra_id: "",
  campo_extra_valor: "",
  campos_extras: "",
  localizacao: "",
  valor_de: "",
  valor_ate: "",
};

/** Lê os filtros pedidos no endereço (ex.: /itens/produtos?situacao_estoque=abaixo_minimo&ativo=true&loja=…). */
export function filtrosDoEndereco(busca: string): FiltrosItens {
  const txt = (nome: string) => doEndereco(nome, busca);
  return {
    ...VAZIO_FILTROS_ITENS,
    q: txt("q"),
    ativo: txt("ativo"),
    grupo_id: txt("grupo_id"),
    // o Início do celular manda `loja`, como na lista do computador
    loja_id: txt("loja") || txt("loja_id"),
    fornecedor_id: txt("fornecedor_id"),
    tag_id: txt("tag_id"),
    situacao_estoque: txt("situacao_estoque"),
    localizacao: txt("localizacao"),
  };
}

export function useAcoesMassaItens(rota: TipoItemRota, sel: ReadonlySet<string>, limpar: () => void) {
  const cfg = TIPOS[rota];
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: confirmNode } = useConfirm();

  const massa = useMutation({
    mutationFn: (body: { acao: "ativar" | "inativar" | "excluir" | "trocar_grupo"; grupo_id?: string }) =>
      api.call(api.client.POST(`/${rota}/acoes-em-massa` as "/produtos/acoes-em-massa", { body: { ids: [...sel], ...body } })),
    onSuccess: (r, v) => {
      toast(`${r.afetados} ${r.afetados === 1 ? cfg.nome : cfg.plural} ${{ ativar: "ativados", inativar: "inativados", excluir: "excluídos", trocar_grupo: "com novo grupo" }[v.acao]}`);
      limpar();
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
    },
    onError: (e) => toast(msgErroSimples(e, "Não foi possível concluir."), "erro"),
  });

  const propsMassa = {
    quantidade: sel.size,
    podeEditar: can(`${cfg.perm}.editar`),
    podeExcluir: can(`${cfg.perm}.excluir`),
    onAcao: (acao: AcaoMassa) => massa.mutate({ acao }),
    confirm,
    confirmarExclusao: {
      nome: cfg.nome,
      plural: cfg.plural,
      detalhe: "Os itens deixam de aparecer nas listas, buscas e vendas. O histórico permanece armazenado.",
    },
  };

  return { massa, propsMassa, confirm, confirmNode };
}

export function lerCamposExtrasFiltro(json: string): Record<string, string> {
  if (!json) return {};
  try {
    const parsed = JSON.parse(json) as unknown;
    return parsed && typeof parsed === "object" ? (parsed as Record<string, string>) : {};
  } catch {
    // melhor-esforço: JSON de filtro de campos extras já vem serializado pela própria tela; valor ilegível volta vazio
    return {};
  }
}

export function contarFiltrosAtivosItens(f: FiltrosItens, ignorarGrupo = false): number {
  let n = 0;
  if (f.ativo) n++;
  if (f.grupo_id && !ignorarGrupo) n++;
  if (f.loja_id) n++;
  if (f.fornecedor_id) n++;
  if (f.tag_id) n++;
  if (f.situacao_estoque) n++;
  if (f.campo_extra_valor) n++;
  if (f.localizacao) n++;
  if (f.valor_de || f.valor_ate) n++;
  n += Object.values(lerCamposExtrasFiltro(f.campos_extras)).filter(Boolean).length;
  return n;
}
