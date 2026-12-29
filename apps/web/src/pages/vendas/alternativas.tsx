// ALT-01: na linha de venda, quando falta saldo (a quantidade passa do saldo da loja ou o item está inativo, como diz a API),
// oferece os itens alternativos que têm saldo. Só sugere: a pessoa toca em «Trocar» (troca a linha e mantém a quantidade);
// nada muda sozinho e a venda nunca é bloqueada. Carregado sob demanda pela linha (lazy), fora do bundle inicial.
import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { qtd } from "../../lib/numeros";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import "./alternativas.css";

type Props = {
  itemId: string;
  quantidade: number;
  nome: string;
  travado: boolean;
  trocar: (alternativoId: string, codigo: string) => void;
  /** ALT-01b: outra fonte da mesma resposta (o campo responde do aparelho sem sinal) e o nome do botão de cada alternativo. */
  buscar?: (quantidade: number) => Promise<Schemas["AlternativasComSaldo"]>;
  acao?: { rotulo: string; aria: string };
};

export default function AlternativasDaLinha({ itemId, quantidade, nome, travado, trocar, buscar, acao = { rotulo: "Alterar", aria: "Substituir por" } }: Props) {
  const [aberto, setAberto] = useState(false);
  // a quantidade só vai à API depois de parar de mudar (digitando «15», não consulta «1» e «15»)
  const qtdAtrasada = useDebouncedValor(quantidade, 400);
  const q = useQuery({
    queryKey: ["alternativas-saldo", itemId, qtdAtrasada, buscar ? "campo" : "venda"],
    ...(buscar ? { networkMode: "always" as const } : {}), // sem sinal a consulta precisa rodar para cair no aparelho
    enabled: !travado,
    staleTime: 15_000,
    queryFn: () => buscar?.(qtdAtrasada || 1) ?? api.call(api.client.GET("/produtos/{id}/alternativas-com-saldo", { params: { path: { id: itemId }, query: { quantidade: String(qtdAtrasada || 1) } } })),
  });
  const lista = q.data?.alternativas ?? [];
  // a consulta falhou: diz que não deu para conferir, em vez de sumir como se não faltasse saldo (TD-ERRO-LISTAS-b)
  if (!travado && q.isError && !q.data) return <ErroOpcoes q={q} oque={`as alternativas com saldo de ${nome}`} />;
  if (travado || !q.data?.falta || lista.length === 0) return null;
  return (
    <div className="alt-linha" data-testid="alt-da-linha">
      <button type="button" className="alt-chip" aria-expanded={aberto} onClick={() => setAberto((v) => !v)} data-testid="alt-chip" aria-label={`Alternativas com saldo para ${nome}: ${lista.length}`}>
        Alternativas com saldo ({lista.length})
      </button>
      {aberto && (
        <ul className="alt-lista">
          {lista.map((a) => (
            <li key={a.id}>
              <span className="alt-info">
                <b>{a.nome}</b>
                <small>
                  {a.codigo} · saldo {qtd(a.saldo)} {a.unidade} · {brl(a.preco)}
                  {!a.cobre_quantidade && " · não atende a quantidade total"}
                </small>
                {a.observacao && <small>{a.observacao}</small>}
              </span>
              <button type="button" className="btn alt-trocar" onClick={() => (trocar(a.alternativo_id, a.codigo), setAberto(false))} data-testid="alt-trocar" aria-label={`${acao.aria} ${a.nome}`}>
                {acao.rotulo}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
