// DRE gerencial no celular (CEL-14B): desenho `dre.webp` — dois cartões de margem/variação, seletor de mês/total,
// linhas hierárquicas clicáveis que abrem os lançamentos em folha (`DreLancamentos`), filtros em folha e sem rolagem lateral.
import { CaretDown, CaretRight, DotsThreeVertical, FileXls, Funnel, GearSix, ListPlus, Printer } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { Fragment, useId } from "react";
import { imprimirDocumento } from "../../../lib/documentos";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio, ErroCarregar } from "../../../ui/ErroCarregar";
import { MesAno } from "../Dre";
import { DreLancamentos, type CelulaDRE } from "../DreLancamentos";
import { buscaDrePadrao, exportarDreCsv, mesDoPeriodoDre, resumoDre, rotuloPeriodoDre, useDreGerencial, type BuscaDRE } from "../dreRegras";
import { OQUE } from "../comum";
import { brlSinal, EstadoSemConexao14b, pctFormatado } from "./comum-14b";
import "./fin-cel-14b.css";

export default function DreCelular() {
  const nav = useNavigate();
  const d = useDreGerencial({ carregarApoio: false });
  const [maisAberto, setMaisAberto] = useEstadoDaTela("dre:cel:mais", false);
  const [coluna, setColuna] = useEstadoDaTela<string>("dre:cel:coluna", "total");
  const idLoja = useId();
  const idPor = useId();
  const idSit = useId();
  const idCentro = useId();
  const idCat = useId();

  const dre = d.dre.data;
  const meses = dre?.meses ?? [];
  const indiceMes = coluna === "total" ? null : meses.findIndex((m) => m.chave === coluna);
  const idxValido = indiceMes !== null && indiceMes >= 0 ? indiceMes : null;
  const colunaRotulo = idxValido === null ? "Total do período" : meses[idxValido].rotulo;
  const colunaChave = idxValido === null ? undefined : meses[idxValido].chave;

  const resumo = resumoDre(dre, idxValido);
  const semRedePausada = !dre && d.dre.isPaused && !d.dre.isError;

  const valorDe = (valores: readonly string[], total: string) => (idxValido === null ? total : (valores[idxValido] ?? "0.00"));
  const pctSobreReceita = (v: string) => {
    const base = resumo?.receitaBase ?? 0;
    if (base <= 0) return "";
    return pctFormatado((Math.abs(Number(v)) / base) * 100, 1);
  };

  const abrirCelula = (v: string, nome: string, alvo: CelulaDRE["alvo"]) => {
    if (Number(v) === 0) return;
    d.setCelulaAberta({ titulo: `${nome} · ${colunaRotulo}`, alvo: { ...alvo, mes: colunaChave } });
  };

  const acoesMais: AcaoDaFolha[] = [
    ...(dre
      ? [
          { rotulo: "Exportar planilha (CSV)", icone: FileXls, aoTocar: () => exportarDreCsv(dre) },
          { rotulo: "Imprimir / salvar PDF", icone: Printer, aoTocar: () => imprimirDocumento() },
          { rotulo: d.todosAbertos ? "Recolher todas as categorias" : "Expandir todas as categorias", icone: ListPlus, aoTocar: d.alternarTodos },
        ]
      : []),
    { rotulo: "Configurar DRE", icone: GearSix, aoTocar: () => void nav({ to: "/financeiro/auxiliares", search: { aba: "dre" } as never }) },
  ];

  return (
    <div className="fin14-cel">
      <Tela
        nome="financeiro-dre"
        topo={
          <Topo
            titulo="DRE gerencial"
            subtitulo={
              d.busca.loja === "todas"
                ? `${rotuloPeriodoDre(d.busca.de, d.busca.ate)} · Todas as lojas`
                : rotuloPeriodoDre(d.busca.de, d.busca.ate)
            }
            aoTocarSubtitulo={() => d.setAvancada(true)}
            aoVoltar={() => window.history.back()}
            acoes={[
              { rotulo: "Filtrar", icone: Funnel, selo: d.filtrosAtivos || undefined, abre: "dialog", aoTocar: () => d.setAvancada(true) },
              { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) },
            ]}
          />
        }
      >
        {semRedePausada ? (
          <EstadoSemConexao14b aoTentar={() => void d.dre.refetch()} />
        ) : d.dre.isLoading && !dre ? (
          <EsqueletoLista linhas={6} />
        ) : d.dre.error || !dre ? (
          <ErroCarregar q={d.dre} oque="a DRE" />
        ) : (
          <>
            {resumo && (
              <div className="fin14-kpis">
                <div className="fin14-kpi">
                  <span>Margem líquida</span>
                  <strong>{resumo.margemAtual !== null ? pctFormatado(resumo.margemAtual, 1) : "—"}</strong>
                  <small>
                    {resumo.margemAnterior !== null && resumo.rotuloAnterior
                      ? `${resumo.rotuloAnterior}: ${pctFormatado(resumo.margemAnterior, 1)}`
                      : `Base: ${brlSinal(resumo.receitaBase)}`}
                  </small>
                </div>
                <div
                  className="fin14-kpi"
                  data-tom={
                    resumo.variacaoValor !== null
                      ? resumo.variacaoValor >= 0
                        ? "sucesso"
                        : "perigo"
                      : resumo.lucroAtual >= 0
                        ? "sucesso"
                        : "perigo"
                  }
                >
                  <span>{resumo.variacaoValor !== null ? "Variação do lucro" : resumo.lucroNome}</span>
                  <strong>{resumo.variacaoValor !== null ? brlSinal(resumo.variacaoValor, true) : brlSinal(resumo.lucroAtual)}</strong>
                  <small>
                    {resumo.variacaoValor !== null && resumo.rotuloAtual && resumo.rotuloAnterior
                      ? `${resumo.variacaoPct !== null ? `${pctFormatado(resumo.variacaoPct, 0)} · ` : ""}${resumo.rotuloAtual} sobre ${resumo.rotuloAnterior}`
                      : d.busca.buscarPor === "movimentacao"
                        ? "Por movimentação"
                        : "Por competência"}
                  </small>
                </div>
              </div>
            )}

            {meses.length > 1 && (
              <Pilulas
                rotulo="Coluna da DRE"
                valor={idxValido === null ? "total" : meses[idxValido].chave}
                aoEscolher={setColuna}
                opcoes={[{ valor: "total", rotulo: "Total" }, ...meses.map((m) => ({ valor: m.chave, rotulo: m.rotulo }))]}
              />
            )}

            <ul className="cel-cartao fin14-dre-lista" aria-label="DRE gerencial" data-testid="dre-lista">
              {d.grupos.map(({ grupo, filhas }) => {
                const id = grupo.id ?? "";
                const aberto = d.abertos.has(id);
                const val = valorDe(grupo.valores, grupo.total);
                const pct = pctSobreReceita(val);
                const temValor = Number(val) !== 0;
                const proLabore = /^pró-labore(?:$|[ (])/i.test(grupo.nome);
                return (
                  <Fragment key={id}>
                    <li className="fin14-dre-item" data-testid={`dre-grupo-${grupo.nome}`}>
                      <div className={`fin14-dre-linha${grupo.tipo === "totalizador" ? " totalizador" : ""}${proLabore ? " prolabore" : ""}`}>
                        {filhas.length > 0 && (
                          <button
                            type="button"
                            className="fin14-dre-exp"
                            onClick={() => d.alternar(id)}
                            aria-expanded={aberto}
                            aria-label={`${aberto ? "Recolher" : "Expandir"} ${grupo.nome}`}
                          >
                            {aberto ? <CaretDown aria-hidden="true" /> : <CaretRight aria-hidden="true" />}
                          </button>
                        )}
                        {temValor ? (
                          <button
                            type="button"
                            className="fin14-dre-corpo"
                            aria-haspopup="dialog"
                            onClick={() => abrirCelula(val, grupo.nome, { linha: id })}
                            data-testid="dre-cel-celular"
                          >
                            <span className="fin14-dre-nome">{grupo.nome}</span>
                            <span className="fin14-dre-nums">
                              <span className={`fin14-dre-val ${Number(val) < 0 ? "fin14-neg" : ""}`}>{brlSinal(val)}</span>
                              {pct && <span className="fin14-dre-pct">{pct}</span>}
                            </span>
                          </button>
                        ) : (
                          <div className="fin14-dre-corpo">
                            <span className="fin14-dre-nome">{grupo.nome}</span>
                            <span className="fin14-dre-nums">
                              <span className="fin14-dre-val">{brlSinal(val)}</span>
                              {pct && <span className="fin14-dre-pct">{pct}</span>}
                            </span>
                          </div>
                        )}
                      </div>
                    </li>

                    {aberto &&
                      filhas.map((l, i) => {
                        const valF = valorDe(l.valores, l.total);
                        const pctF = pctSobreReceita(valF);
                        const temValorF = Number(valF) !== 0;
                        const alvo = l.id ? { linha: l.id } : { linha: l.grupo_id ?? "", proprias: true };
                        return (
                          <li key={l.id ?? `s${i}`} className="fin14-dre-item">
                            <div className="fin14-dre-linha filha">
                              {temValorF ? (
                                <button
                                  type="button"
                                  className="fin14-dre-corpo"
                                  aria-haspopup="dialog"
                                  onClick={() => abrirCelula(valF, l.nome, alvo)}
                                  data-testid="dre-cel-celular"
                                >
                                  <span className="fin14-dre-nome">
                                    {l.nome}
                                    {l.padrao && <span className="fin14-dre-tag">Padrão</span>}
                                  </span>
                                  <span className="fin14-dre-nums">
                                    <span className={`fin14-dre-val ${Number(valF) < 0 ? "fin14-neg" : ""}`}>{brlSinal(valF)}</span>
                                    {pctF && <span className="fin14-dre-pct">{pctF}</span>}
                                  </span>
                                </button>
                              ) : (
                                <div className="fin14-dre-corpo">
                                  <span className="fin14-dre-nome">
                                    {l.nome}
                                    {l.padrao && <span className="fin14-dre-tag">Padrão</span>}
                                  </span>
                                  <span className="fin14-dre-nums">
                                    <span className="fin14-dre-val">{brlSinal(valF)}</span>
                                    {pctF && <span className="fin14-dre-pct">{pctF}</span>}
                                  </span>
                                </div>
                              )}
                            </div>
                          </li>
                        );
                      })}
                  </Fragment>
                );
              })}

              {dre.fora_dre_total !== "0.00" && (
                <li className="fin14-dre-item">
                  <div className="fin14-dre-linha fora">
                    <button
                      type="button"
                      className="fin14-dre-corpo"
                      aria-haspopup="dialog"
                      onClick={() => abrirCelula(valorDe(dre.fora_dre, dre.fora_dre_total), "Fora da DRE", { fora: true })}
                    >
                      <span className="fin14-dre-nome">Fora da DRE</span>
                      <span className="fin14-dre-nums">
                        <span className="fin14-dre-val">{brlSinal(valorDe(dre.fora_dre, dre.fora_dre_total))}</span>
                      </span>
                    </button>
                  </div>
                </li>
              )}
            </ul>

            <Recolhivel titulo="Como a DRE é calculada" classe="fin14-rec">
              <p className="fin14-mudo">
                Os grupos somam as contas do plano vinculadas a cada categoria em Configurar DRE. Toque em qualquer valor diferente de zero para consultar os lançamentos correspondentes.
              </p>
            </Recolhivel>
          </>
        )}
      </Tela>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      <FolhaDeFiltros
        aberta={d.avancada}
        titulo="Filtrar DRE gerencial"
        onFechar={() => d.setAvancada(false)}
        onLimpar={() => {
          d.aplicar(buscaDrePadrao());
          setColuna("total");
        }}
        onAplicar={() => {
          d.aplicar(d.rascunho);
          setColuna("total");
          d.setAvancada(false);
        }}
        rotuloAplicar="Aplicar filtros"
      >
        <div className="fin14-stack" data-testid="dre-busca-avancada">
          <ErroApoio
            consultas={[
              [d.centros, OQUE.centros],
              [d.categorias, OQUE.categorias],
            ]}
          />
          <div className="fin14-grupo">
            <span className="fin14-rotulo">Atalhos de período</span>
            <Pilulas
              rotulo="Atalhos de período"
              valor={
                d.rascunho.de === d.rascunho.ate && d.rascunho.de === mesDoPeriodoDre(-1)
                  ? "passado"
                  : d.rascunho.de === d.rascunho.ate && d.rascunho.de === mesDoPeriodoDre(0)
                    ? "atual"
                    : d.rascunho.de === d.rascunho.ate && d.rascunho.de === mesDoPeriodoDre(1)
                      ? "proximo"
                      : d.rascunho.de === mesDoPeriodoDre(-2) && d.rascunho.ate === mesDoPeriodoDre(0)
                        ? "3meses"
                        : null
              }
              aoEscolher={(v) => {
                if (v === "3meses") d.setRascunho({ ...d.rascunho, de: mesDoPeriodoDre(-2), ate: mesDoPeriodoDre(0) });
                else {
                  const deslocar = v === "passado" ? -1 : v === "proximo" ? 1 : 0;
                  const k = mesDoPeriodoDre(deslocar);
                  d.setRascunho({ ...d.rascunho, de: k, ate: k });
                }
              }}
              opcoes={[
                { valor: "passado", rotulo: "Mês passado" },
                { valor: "atual", rotulo: "Este mês" },
                { valor: "proximo", rotulo: "Próximo mês" },
                { valor: "3meses", rotulo: "Últimos 3 meses" },
              ]}
            />
          </div>

          <MesAno rotulo="Período inicial" valor={d.rascunho.de} onChange={(v) => d.setRascunho({ ...d.rascunho, de: v, ate: v > d.rascunho.ate ? v : d.rascunho.ate })} />
          <MesAno rotulo="Período final" valor={d.rascunho.ate} onChange={(v) => d.setRascunho({ ...d.rascunho, ate: v, de: v < d.rascunho.de ? v : d.rascunho.de })} />

          <div className="fin14-campo">
            <label htmlFor={idLoja}>Loja</label>
            <select id={idLoja} value={d.rascunho.loja} onChange={(e) => d.setRascunho({ ...d.rascunho, loja: e.target.value })}>
              <option value="">{d.me.data?.loja_atual?.nome ?? "Loja atual"}</option>
              <option value="todas">Todas as lojas</option>
            </select>
          </div>
          <div className="fin14-campo">
            <label htmlFor={idPor}>Buscar por</label>
            <select id={idPor} value={d.rascunho.buscarPor} onChange={(e) => d.setRascunho({ ...d.rascunho, buscarPor: e.target.value as BuscaDRE["buscarPor"] })}>
              <option value="movimentacao">Data de movimentação</option>
              <option value="competencia">Data de competência</option>
            </select>
          </div>
          <div className="fin14-campo">
            <label htmlFor={idSit}>Situação</label>
            <select id={idSit} value={d.rascunho.situacao} onChange={(e) => d.setRascunho({ ...d.rascunho, situacao: e.target.value })}>
              <option value="">Todas</option>
              <option value="em_aberto">Em aberto</option>
              <option value="em_atraso">Em atraso</option>
              <option value="pago">Pago</option>
            </select>
          </div>
          <div className="fin14-campo">
            <label htmlFor={idCentro}>Centro de custo</label>
            <select id={idCentro} value={d.rascunho.centro} onChange={(e) => d.setRascunho({ ...d.rascunho, centro: e.target.value })}>
              <option value="">Todos</option>
              {(d.centros.data ?? [])
                .filter((c) => c.ativo)
                .map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.nome}
                  </option>
                ))}
            </select>
          </div>
          <div className="fin14-campo">
            <label htmlFor={idCat}>Categoria</label>
            <select id={idCat} value={d.rascunho.categoria} onChange={(e) => d.setRascunho({ ...d.rascunho, categoria: e.target.value })}>
              <option value="">Todas</option>
              {d.catGrupos.map((g) => (
                <optgroup key={g.id} label={g.nome}>
                  <option value={g.id}>Todo o grupo</option>
                  {(d.categorias.data ?? [])
                    .filter((c) => c.parent_id === g.id)
                    .map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.nome}
                      </option>
                    ))}
                </optgroup>
              ))}
            </select>
          </div>
          <label className="fin14-campo-check">
            <input type="checkbox" checked={d.rascunho.transf} onChange={(e) => d.setRascunho({ ...d.rascunho, transf: e.target.checked })} />
            <span>Exibir transferências</span>
          </label>
        </div>
      </FolhaDeFiltros>

      {d.celulaAberta && <DreLancamentos celula={d.celulaAberta} filtros={d.filtros} onClose={() => d.setCelulaAberta(null)} />}
    </div>
  );
}
