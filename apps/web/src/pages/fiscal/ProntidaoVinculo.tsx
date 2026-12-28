import { useQuery } from "@tanstack/react-query";
import { dataBR } from "../../lib/format";
import { api } from "../../lib/session";
import { ErroOpcoes } from "../../ui/ErroCarregar";

const COR = { ok: "sit-verde", atencao: "sit-amarelo", erro: "sit-vermelho" } as const;
const ROTULO = { ok: "OK", atencao: "Atenção", erro: "Pendente" } as const;

/**
 * Selo «Pronto para 14/12» do vínculo de pagamento (X-36c): esquemas XSD embutidos (PL 010h v1.03), chave da loja e cadastro de
 * transações. Só informa; não liga a chave. Verde = nada bloqueia, vermelho = há pendência.
 */
export function ProntidaoVinculo({ lojaId }: { lojaId: string }) {
  const q = useQuery({
    queryKey: ["fiscal-vinculo-prontidao", lojaId],
    queryFn: () => api.call(api.client.GET("/fiscal/vinculo-pagamento/prontidao", { params: { query: { loja_id: lojaId || undefined } } })),
    enabled: !!lojaId,
  });
  const p = q.data;
  if (!p) return <ErroOpcoes q={q} oque="a prontidão do vínculo de pagamento" />;
  const dia = dataBR(`${p.data_alvo}T12:00:00`).slice(0, 5);
  return (
    <div className="fis-banner" data-testid="prontidao-vinculo" data-pronto={p.pronto ? "sim" : "nao"} role="status" style={{ flexDirection: "column", alignItems: "stretch", gap: 8 }}>
      <div style={{ display: "flex", flexWrap: "wrap", gap: 8, alignItems: "center" }}>
        <span className={`status ${p.pronto ? "sit-verde" : "sit-vermelho"}`} data-testid="selo-prontidao">
          {p.pronto ? `Pronto para ${dia}` : `Não está pronto para ${dia}`}
        </span>
        <small>
          A partir de {dia} o autorizador aceita o vínculo de pagamento; a omissão não gera rejeição. Reflete a configuração salva e não ativa nada.
        </small>
      </div>
      <ul style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gap: 6 }}>
        {p.verificacoes.map((v) => (
          <li key={v.codigo} data-testid={`prontidao-${v.codigo}`} style={{ display: "flex", flexWrap: "wrap", gap: 8, alignItems: "baseline" }}>
            <span className={`status ${COR[v.situacao]}`}>{ROTULO[v.situacao]}</span>
            <b>{v.titulo}</b>
            <small>{v.detalhe}</small>
          </li>
        ))}
      </ul>
    </div>
  );
}
