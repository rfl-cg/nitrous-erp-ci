// CT-10: a marca da linha da compra (uso e consumo ou ativo imobilizado) e o «Mais opções» que marca a linha já lançada. Vem num
// pedaço à parte para não crescer o da tela de compras (teto do bundle).
import { useEffect, useRef } from "react";
import { msgErroSimples } from "../../lib/erro";
import { api } from "../../lib/session";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { Popover, useToast } from "../../ui/ui";
import type { Linha } from "./Compras";

// o item que não é mercadoria vira o serviço genérico da marca: uso e consumo (YT-01) ou ativo imobilizado (CT-10)
// acao-sem-aviso:ok quem chama (ignorarDaNota, na tela, e o menu abaixo) trata a recusa e avisa com toast
export async function linhaDaMarca(ativo: boolean, resto: Pick<Linha, "n_item_xml" | "detalhes" | "quantidade" | "custo_unit" | "desconto">): Promise<Linha> {
  const s = await api.call(ativo ? api.client.POST("/servicos/ativo-imobilizado") : api.client.POST("/servicos/uso-consumo"));
  return { ...resto, item_id: s.id, tipo: "servico", nome: s.nome, codigo: s.codigo, unidade: s.unidade_sigla, ...(ativo ? { ativo_imobilizado: true } : { uso_consumo: true }) };
}

export const avisoDaMarca = (ativo: boolean) => `Item ${ativo ? "do ativo imobilizado" : "de uso e consumo"}: entra só no financeiro, sem estoque.`;

// marcar troca o item da linha, e a tela a monta de novo: a linha nova pega o foco no «Mais opções» dela
let focarEm: Linha | undefined;

// a linha que já está na compra (digitada ou ligada a um produto) também se marca: mantém o item da NF-e, a quantidade e o valor
export function MarcasDaLinha({ linha: l, aoTrocar }: { linha: Linha; aoTrocar: (nova: Linha) => void }) {
  const toast = useToast();
  const caixa = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    if (l !== focarEm) return;
    focarEm = undefined;
    caixa.current?.querySelector("button")?.focus();
  }, [l]);
  const marcar = async (ativo: boolean) => {
    try {
      const nome = l.tipo === "produto" ? [l.nome, l.detalhes].filter(Boolean).join(" · ") : l.detalhes;
      focarEm = await linhaDaMarca(ativo, { n_item_xml: l.n_item_xml, detalhes: nome.slice(0, 500), quantidade: l.quantidade, custo_unit: l.custo_unit, desconto: l.desconto });
      aoTrocar(focarEm);
      toast(avisoDaMarca(ativo));
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível marcar o item agora."), "erro");
    }
  };
  return (
    <span ref={caixa}>
      <Popover align="left" titulo={l.nome} trigger={gatilhoMais({ soIcone: true, classe: "icon-btn linha-marcar", rotulo: `Mais opções de ${l.nome}`, testid: "linha-marcar" })}>
        {(close) => (
          <>
            {!l.uso_consumo && (
              <button type="button" className="it" onClick={() => (close(), marcar(false))}>
                Marcar como uso e consumo
              </button>
            )}
            {!l.ativo_imobilizado && (
              <button type="button" className="it" onClick={() => (close(), marcar(true))}>
                Marcar como ativo imobilizado
              </button>
            )}
          </>
        )}
      </Popover>
    </span>
  );
}
