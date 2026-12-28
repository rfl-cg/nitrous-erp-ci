import { ArrowRight, ChartLine } from "@phosphor-icons/react";
import { Link, useParams } from "@tanstack/react-router";
import { useCan } from "../../lib/session";
import { Empty, Spinner } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, opcoesFalharam } from "../../ui/ErroCarregar";
import { GRUPOS, nomeGrupo, useCatalogo, type RelatorioInfo } from "./comum";
import { CartoesPersonalizados } from "./Personalizados";

// Relatórios que já existem em outros módulos: o hub só aponta para eles (nada se move).
const JA_DISPONIVEIS = [
  { titulo: "DRE gerencial", texto: "Receitas, custos e despesas por mês, em Financeiro.", to: "/financeiro/dre", perm: "financeiro.relatorios.ver" },
  { titulo: "Fluxo de caixa", texto: "Entradas, saídas e saldo por período, em Financeiro.", to: "/financeiro/fluxo-de-caixa", perm: "financeiro.relatorios.ver" },
  { titulo: "Comissão por venda", texto: "Comissão dos vendedores por período, em Vendas.", to: "/vendas/comissoes", perm: "vendas.comissoes.ver" },
  { titulo: "Movimentações por produto", texto: "Entradas e saídas de estoque, em Estoque.", to: "/estoque/movimentacoes", perm: "estoque.movimentacoes.ver" },
] as const;

function Cartao({ r }: { r: RelatorioInfo }) {
  return (
    <Link to="/relatorios/$grupo/$id" params={{ grupo: r.grupo, id: r.id }} className="rel-card" data-testid={`relatorio-${r.id}`}>
      <b>{r.titulo}</b>
      <p>{r.descricao}</p>
      <span className="ir">
        Abrir relatório <ArrowRight className="ic" style={{ verticalAlign: -2 }} />
      </span>
    </Link>
  );
}

export function RelatoriosHub() {
  const cat = useCatalogo();
  const can = useCan();
  const fora = JA_DISPONIVEIS.filter((j) => can(j.perm));
  const lista = cat.data ?? [];
  const podeCriar = can("relatorios.personalizados.editar");
  return (
    <div className="rel-raiz">
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Relatórios</div>
          <h1>Todos os relatórios</h1>
        </div>
        <div className="actions">
          <Link to="/relatorios/agendados" className="btn" data-testid="hub-agendados">
            Envios agendados
          </Link>
          {podeCriar && (
            <Link to="/relatorios/personalizados/novo" className="btn primary" data-testid="hub-novo-personalizado">
              Novo relatório
            </Link>
          )}
        </div>
      </div>
      <AvisoAtualizar q={cat} />
      {cat.isLoading ? (
        <Spinner />
      ) : opcoesFalharam(cat) ? (
        <ErroCarregar q={cat} oque="os relatórios" />
      ) : lista.length === 0 && fora.length === 0 ? (
        <Empty icon={<ChartLine className="ic" />} title="Nenhum relatório disponível" text="Você ainda não tem permissão para ver relatórios. Solicite ao administrador." />
      ) : (
        <div className="rel-hub reveal" data-testid="relatorios-hub">
          {lista.length > 0 && (
            <section className="rel-grupo" data-testid="relatorios-personalizados-grupo">
              <h2>
                <Link to="/relatorios/personalizados">Personalizados</Link>
                <small>seus e da equipe</small>
              </h2>
              <CartoesPersonalizados podeCriar={podeCriar} />
            </section>
          )}
          {GRUPOS.map((g) => {
            const rs = lista.filter((r) => r.grupo === g.id);
            if (rs.length === 0) return null;
            return (
              <section key={g.id} className="rel-grupo">
                <h2>
                  <Link to="/relatorios/$grupo" params={{ grupo: g.id }}>
                    {g.nome}
                  </Link>
                  <small>{rs.length === 1 ? "1 relatório" : `${rs.length} relatórios`}</small>
                </h2>
                <div className="rel-cards">
                  {rs.map((r) => (
                    <Cartao key={r.id} r={r} />
                  ))}
                </div>
              </section>
            );
          })}
          {fora.length > 0 && (
            <section className="rel-grupo">
              <h2>
                Já disponível <small>em outros módulos</small>
              </h2>
              <div className="rel-cards">
                {fora.map((j) => (
                  <Link key={j.to} to={j.to} className="rel-card fora">
                    <b>{j.titulo}</b>
                    <p>{j.texto}</p>
                    <span className="ir">
                      Abrir <ArrowRight className="ic" style={{ verticalAlign: -2 }} />
                    </span>
                  </Link>
                ))}
              </div>
            </section>
          )}
        </div>
      )}
    </div>
  );
}

/** Um grupo do hub (Cadastros, Vendas…): os cartões dos relatórios dele. */
export function RelatoriosGrupo() {
  const { grupo } = useParams({ strict: false }) as { grupo: string };
  const cat = useCatalogo();
  const rs = (cat.data ?? []).filter((r) => r.grupo === grupo);
  return (
    <div className="rel-raiz">
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            {grupo === "logs" ? <Link to="/configuracoes">Configurações</Link> : <Link to="/relatorios">Relatórios</Link>}
          </div>
          <h1>Relatórios de {nomeGrupo(grupo).toLowerCase()}</h1>
        </div>
      </div>
      <AvisoAtualizar q={cat} />
      {cat.isLoading ? (
        <Spinner />
      ) : opcoesFalharam(cat) ? (
        <ErroCarregar q={cat} oque="os relatórios" />
      ) : rs.length === 0 ? (
        <Empty icon={<ChartLine className="ic" />} title="Nenhum relatório neste grupo por enquanto" text="Os relatórios são disponibilizados por etapas. Veja os disponíveis em Todos os relatórios." action={<Link to="/relatorios" className="btn">Todos os relatórios</Link>} />
      ) : (
        <div className="rel-cards reveal" style={{ marginTop: 18 }} data-testid="relatorios-grupo">
          {rs.map((r) => (
            <Cartao key={r.id} r={r} />
          ))}
        </div>
      )}
    </div>
  );
}
