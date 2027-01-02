// Hub e grupos de relatórios no celular (CEL-16A): desenho `relatorios.webp`.
// Busca instantânea com microfone, relatórios favoritos, relatórios por área com contagem, personalizados e envios agendados.
import { LinkDaCentral } from "../../registros/LinkDaCentral";
import {
  AddressBook,
  CalendarCheck,
  CaretRight,
  ChartLine,
  Package,
  Plus,
  Receipt,
  SealCheck,
  ShieldCheck,
  SlidersHorizontal,
  Star,
  TrendUp,
  Wallet,
  type Icon,
} from "@phosphor-icons/react";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { useMemo } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular } from "../../../ui/celular/ListaCelular";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { AvisoAtualizar, ErroCarregar, ErroOpcoes, opcoesFalharam } from "../../../ui/ErroCarregar";
import { Microfone } from "../../../ui/Microfone";
import { Empty } from "../../../ui/ui";
import { EstadoSemConexao14b } from "../../financeiro/celular/comum-14b";
import { nomeGrupo, useCatalogo, type RelatorioInfo } from "../comum";
import { NOME_ANTIGO, useHubRelatorios, useRelatoriosFavoritos } from "../hubRegras";
import { usePersonalizados } from "../Personalizados";
import "./relatorios-celular.css";

const ICONE_GRUPO: Record<string, Icon> = {
  vendas: Receipt,
  estoque: Package,
  financeiro: Wallet,
  fiscal: SealCheck,
  cadastros: AddressBook,
  logs: ShieldCheck,
};

function normalizar(s: string): string {
  return s.normalize("NFD").replace(/\p{Diacritic}/gu, "").toLowerCase();
}

function LinhaRelatorio({ r, favorito, aoAlternarFavorito }: { r: RelatorioInfo; favorito: boolean; aoAlternarFavorito: () => void }) {
  return (
    <div className="rel16-fav-row">
      <Link to="/relatorios/$grupo/$id" params={{ grupo: r.grupo, id: r.id }} className="rel16-fav-link" data-testid={`relatorio-${r.id}`}>
        <span className="rel16-fav-txt">
          <strong>{r.titulo}</strong>
          {r.descricao && <small>{r.descricao}</small>}
        </span>
      </Link>
      <button
        type="button"
        className="rel16-fav-bt"
        aria-pressed={favorito}
        aria-label={favorito ? `Remover ${r.titulo} dos favoritos` : `Adicionar ${r.titulo} aos favoritos`}
        onClick={aoAlternarFavorito}
      >
        <Star weight={favorito ? "fill" : "regular"} aria-hidden="true" />
      </button>
      <CaretRight className="rel16-fav-seta" aria-hidden="true" />
    </div>
  );
}

export function HubCelular() {
  const nav = useNavigate();
  const { cat, lista, fora, podeCriar, podeROI, porGrupo } = useHubRelatorios();
  const { favoritos, ehFavorito, alternarFavorito } = useRelatoriosFavoritos(lista);
  const personalizados = usePersonalizados();
  const [busca, setBusca] = useEstadoDaTela("relatorios:hub:busca", "");

  const termo = normalizar(busca.trim());
  const filtrados = useMemo(() => {
    if (!termo) return [];
    return lista.filter((r) => normalizar(`${r.titulo} ${r.descricao} ${nomeGrupo(r.grupo)} ${NOME_ANTIGO[r.id] ?? ""}`).includes(termo));
  }, [lista, termo]);
  const persFiltrados = useMemo(() => {
    const itens = personalizados.data ?? [];
    if (!termo) return [];
    return itens.filter((s) => normalizar(`${s.nome} ${s.fonte_titulo}`).includes(termo));
  }, [personalizados.data, termo]);
  const foraFiltrados = useMemo(() => {
    if (!termo) return [];
    return fora.filter((j) => normalizar(`${j.titulo} ${j.texto}`).includes(termo));
  }, [fora, termo]);

  const semRedePausada = !cat.data && cat.isPaused && !cat.isError;

  return (
    <div className="rel-raiz rel16-cel">
      <Tela
        nome="relatorios-hub"
        topo={
          <Topo
            titulo="Relatórios"
            aoVoltar={() => window.history.back()}
            acoes={[
              { rotulo: "Envios agendados", icone: CalendarCheck, testid: "hub-agendados", aoTocar: () => void nav({ to: "/relatorios/agendados" }) },
              podeCriar ? { rotulo: "Novo relatório", icone: Plus, testid: "hub-novo-personalizado", aoTocar: () => void nav({ to: "/relatorios/personalizados/novo" }) } : undefined,
            ]}
          />
        }
      >
        <AvisoAtualizar q={cat} />
        <ErroOpcoes q={personalizados} oque="os relatórios salvos" />
        {semRedePausada ? (
          <EstadoSemConexao14b aoTentar={() => void cat.refetch()} />
        ) : cat.isLoading ? (
          <EsqueletoLista linhas={6} />
        ) : opcoesFalharam(cat) ? (
          <ErroCarregar q={cat} oque="os relatórios" />
        ) : lista.length === 0 && fora.length === 0 ? (
          <Empty icon={<ChartLine className="ic" />} title="Nenhum relatório disponível" text="Você ainda não tem permissão para ver relatórios. Solicite ao administrador." />
        ) : (
          <div className="fin14-stack" data-testid="relatorios-hub">
            <BuscaCelular
              rotulo="Nome ou assunto do relatório"
              valor={busca}
              aoMudar={setBusca}
              ditado={<Microfone aoTexto={setBusca} />}
            />

            {termo ? (
              filtrados.length === 0 && persFiltrados.length === 0 && foraFiltrados.length === 0 ? (
                <Empty icon={<ChartLine className="ic" />} title="Nenhum relatório encontrado" text="Altere o termo da busca para ver outros relatórios disponíveis." />
              ) : (
                <>
                  {filtrados.length > 0 && (
                    <Secao titulo={`Relatórios encontrados (${filtrados.length})`}>
                      {filtrados.map((r) => (
                        <LinhaRelatorio key={r.id} r={r} favorito={ehFavorito(r.id)} aoAlternarFavorito={() => alternarFavorito(r.id)} />
                      ))}
                    </Secao>
                  )}
                  {persFiltrados.length > 0 && (
                    <Secao titulo="Relatórios personalizados">
                      <ul className="cel-lista-ul">
                        {persFiltrados.map((s) => (
                          <Linha
                            key={s.id}
                            titulo={s.nome}
                            secundaria={s.fonte_titulo}
                            href={`/relatorios/personalizados/${s.id}`}
                            aoTocar={() => void nav({ to: "/relatorios/personalizados/$id", params: { id: s.id } })}
                            seta
                          />
                        ))}
                      </ul>
                    </Secao>
                  )}
                  {foraFiltrados.length > 0 && (
                    <Secao titulo="Em outros módulos">
                      <ul className="cel-lista-ul">
                        {foraFiltrados.map((j) => (
                          <Linha key={j.to} titulo={j.titulo} secundaria={j.texto} href={j.to} aoTocar={() => void nav({ to: j.to })} seta />
                        ))}
                      </ul>
                    </Secao>
                  )}
                </>
              )
            ) : (
              <>
                {favoritos.length > 0 && (
                  <Secao titulo="Relatórios favoritos">
                    {favoritos.map((r) => (
                      <LinhaRelatorio key={r.id} r={r} favorito={ehFavorito(r.id)} aoAlternarFavorito={() => alternarFavorito(r.id)} />
                    ))}
                  </Secao>
                )}

                {porGrupo.length > 0 && (
                  <Secao titulo="Relatórios por área">
                    <ul className="cel-lista-ul">
                      {porGrupo.map((g) => {
                        const Icone = ICONE_GRUPO[g.id] ?? ChartLine;
                        return (
                          <Linha
                            key={g.id}
                            titulo={g.nome}
                            valor={String(g.itens.length)}
                            inicio={<Icone className="rel16-area-ic" aria-hidden="true" />}
                            href={`/relatorios/${g.id}`}
                            aoTocar={() => void nav({ to: "/relatorios/$grupo", params: { grupo: g.id } })}
                            seta
                          />
                        );
                      })}
                    </ul>
                  </Secao>
                )}

                {lista.length > 0 && (
                  <Secao titulo="Personalizados e agendamentos" testid="relatorios-personalizados-grupo">
                    <ul className="cel-lista-ul">
                      <Linha
                        titulo="Relatórios personalizados"
                        secundaria={personalizados.data ? `${personalizados.data.length} ${personalizados.data.length === 1 ? "relatório salvo" : "relatórios salvos"}` : "Seus relatórios e da equipe"}
                        inicio={<SlidersHorizontal className="rel16-area-ic" aria-hidden="true" />}
                        href="/relatorios/personalizados"
                        aoTocar={() => void nav({ to: "/relatorios/personalizados" })}
                        seta
                      />
                      <Linha
                        titulo="Envios agendados"
                        secundaria="Relatórios automáticos por e-mail"
                        inicio={<CalendarCheck className="rel16-area-ic" aria-hidden="true" />}
                        href="/relatorios/agendados"
                        aoTocar={() => void nav({ to: "/relatorios/agendados" })}
                        seta
                      />
                      {podeROI && (
                        <Linha
                          titulo="Retorno sobre investimento"
                          secundaria="Campanhas, promoções e compras"
                          inicio={<TrendUp className="rel16-area-ic" aria-hidden="true" />}
                          href="/relatorios/roi"
                          aoTocar={() => void nav({ to: "/relatorios/roi" })}
                          seta
                        />
                      )}
                    </ul>
                  </Secao>
                )}

                {fora.length > 0 && (
                  <Secao titulo="Em outros módulos">
                    <ul className="cel-lista-ul">
                      {fora.map((j) => (
                        <Linha key={j.to} titulo={j.titulo} secundaria={j.texto} href={j.to} aoTocar={() => void nav({ to: j.to })} seta />
                      ))}
                    </ul>
                  </Secao>
                )}
              </>
            )}
          </div>
        )}
      </Tela>
    </div>
  );
}

export function GrupoCelular() {
  const { grupo } = useParams({ strict: false }) as { grupo: string };
  const nav = useNavigate();
  const cat = useCatalogo();
  const todos = useMemo(() => cat.data ?? [], [cat.data]);
  const rs = useMemo(() => todos.filter((r) => r.grupo === grupo), [todos, grupo]);
  const { ehFavorito, alternarFavorito } = useRelatoriosFavoritos(todos);
  const [busca, setBusca] = useEstadoDaTela(`relatorios:grupo:${grupo}:busca`, "");

  const termo = normalizar(busca.trim());
  const filtrados = useMemo(() => {
    if (!termo) return rs;
    return rs.filter((r) => normalizar(`${r.titulo} ${r.descricao}`).includes(termo));
  }, [rs, termo]);

  const semRedePausada = !cat.data && cat.isPaused && !cat.isError;

  return (
    <div className="rel-raiz rel16-cel">
      <Tela
        nome={`relatorios-grupo-${grupo}`}
        topo={
          <Topo
            titulo={`Relatórios de ${nomeGrupo(grupo).toLowerCase()}`}
            aoVoltar={() => void nav({ to: grupo === "logs" ? "/configuracoes" : "/relatorios" })}
          />
        }
      >
        <LinkDaCentral grupo={grupo} />
        <AvisoAtualizar q={cat} />
        {semRedePausada ? (
          <EstadoSemConexao14b aoTentar={() => void cat.refetch()} />
        ) : cat.isLoading ? (
          <EsqueletoLista linhas={5} />
        ) : opcoesFalharam(cat) ? (
          <ErroCarregar q={cat} oque="os relatórios" />
        ) : rs.length === 0 ? (
          <Empty
            icon={<ChartLine className="ic" />}
            title="Nenhum relatório neste grupo por enquanto"
            text="Os relatórios são disponibilizados por etapas. Veja os disponíveis em Todos os relatórios."
            action={<Link to="/relatorios" className="btn">Todos os relatórios</Link>}
          />
        ) : (
          <div className="fin14-stack" data-testid="relatorios-grupo">
            <BuscaCelular
              rotulo="Buscar relatório neste grupo"
              valor={busca}
              aoMudar={setBusca}
              ditado={<Microfone aoTexto={setBusca} />}
            />
            {filtrados.length === 0 ? (
              <Empty icon={<ChartLine className="ic" />} title="Nenhum relatório encontrado" text="Altere o termo da busca para ver os relatórios deste grupo." />
            ) : (
              <div className="cel-cartao">
                {filtrados.map((r) => (
                  <LinhaRelatorio key={r.id} r={r} favorito={ehFavorito(r.id)} aoAlternarFavorito={() => alternarFavorito(r.id)} />
                ))}
              </div>
            )}
          </div>
        )}
      </Tela>
    </div>
  );
}
