import "../plano.css";
import "../../shell/aviso-plano.css";
import { useQuery } from "@tanstack/react-query";
import { Link, useParams, useSearch } from "@tanstack/react-router";
import { brl } from "../../lib/format";
import { useCan } from "../../lib/session";
import { modulos } from "../../shell/modules";
import { servicosQuery, useServicos } from "../../shell/servicos";
import { destinoDoItem, telasDoServico } from "../../shell/servicos-regras";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Spinner } from "../../ui/ui";

/** SAAS-03: a página de um serviço fora do plano. Não contrata nem envia nada: explica e leva aos registros. */
export function ServicoPagina() {
  const { codigo } = useParams({ strict: false }) as { codigo: string };
  const { tela } = useSearch({ strict: false }) as { tela?: string };
  const q = useQuery(servicosQuery);
  const { fora } = useServicos();
  const can = useCan();
  if (q.isPending) return <Spinner />;
  if (estadoDaLista(q, false) === "erro") return <ErroCarregar q={q} oque="o serviço" />;
  const servico = q.data?.servicos?.find((s) => s.codigo === codigo);
  if (!servico || servico.contratado) {
    return (
      <div className="plano-pagina">
        <div className="page-head"><h1>{servico ? servico.nome : "Serviço"}</h1></div>
        <section className="plano-card" data-testid="servico-sem-restricao">
          <p>{servico ? "Este serviço está disponível para a empresa." : "Não há restrição registrada para este serviço."}</p>
          <p><Link to="/" className="aviso-plano-link">Ir para o Início</Link></p>
        </section>
      </div>
    );
  }
  // só leva a uma tela do próprio menu: o endereço nunca vem do parâmetro
  const telas = telasDoServico(modulos, fora, can, codigo);
  const origem = telas.find((s) => destinoDoItem(s) === tela) ?? telas[0];
  return (
    <div className="plano-pagina" data-testid="servico-pagina">
      <div className="page-head"><h1>{servico.nome}</h1></div>
      <section className="plano-card reveal" aria-label="Situação do serviço">
        <b>Este serviço não está incluído no plano da empresa.</b>
        <p>{servico.descricao}</p>
        <p data-testid="servico-preco">{servico.preco_mensal != null && servico.preco_mensal !== "" ? `${brl(servico.preco_mensal)} por mês` : "Preço não definido"}</p>
      </section>
      <section className="plano-card reveal" aria-label="Dados já registrados">
        <p>Os dados já registrados continuam disponíveis para consulta e exportação.</p>
        {origem && <p><Link to={origem.to} search={origem.search as never} className="aviso-plano-link">Consultar os registros</Link></p>}
        <p>Para contratar, fale com o suporte do Nitrous.</p>
      </section>
    </div>
  );
}
