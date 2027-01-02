import { ArrowRight, ChartLine } from "@phosphor-icons/react";
import { Link, useParams } from "@tanstack/react-router";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { LinkDaCentral } from "../registros/LinkDaCentral";
import { AvisoAtualizar, ErroCarregar, opcoesFalharam } from "../../ui/ErroCarregar";
import { Empty, Spinner } from "../../ui/ui";
import { GRUPOS, nomeGrupo, useCatalogo, type RelatorioInfo } from "./comum";
import { useHubRelatorios } from "./hubRegras";
import { CartoesPersonalizados } from "./Personalizados";
import { semRede } from "./SemRede";

const HubCelular = lazy(() => import("./celular/HubCelular").then((m) => ({ default: m.HubCelular })));
const GrupoCelular = lazy(() => import("./celular/HubCelular").then((m) => ({ default: m.GrupoCelular })));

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

function RelatoriosHubMesa() {
  const { cat, lista, fora, podeCriar } = useHubRelatorios();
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
      {cat.isLoading || semRede(cat) ? (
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

export function RelatoriosHub() {
  return <VistaPorModo celular={<HubCelular />} mesa={<RelatoriosHubMesa />} />;
}

/** Um grupo do hub (Cadastros, Vendas…): os cartões dos relatórios dele. */
function RelatoriosGrupoMesa() {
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
        <LinkDaCentral grupo={grupo} />
      </div>
      <AvisoAtualizar q={cat} />
      {cat.isLoading || semRede(cat) ? (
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

export function RelatoriosGrupo() {
  return <VistaPorModo celular={<GrupoCelular />} mesa={<RelatoriosGrupoMesa />} />;
}
