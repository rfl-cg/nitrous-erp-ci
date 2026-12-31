// Orçamento de despesas no celular (CEL-14B): molde `relatorio.webp` — total anual orçado e realizado no topo,
// barras de execução por categoria e folha de edição mensal por categoria com pergunta ao fechar e trava de envio.
import { ChartBar, Funnel } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, plural } from "../../../lib/format";
import { n2 } from "../../../lib/numeros";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Folha, FolhaDeFiltros } from "../../../ui/celular/Folha";
import { BuscaCelular } from "../../../ui/celular/ListaCelular";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { Microfone } from "../../../ui/Microfone";
import { Button, Empty } from "../../../ui/ui";
import { mv, OQUE } from "../comum";
import {
  ACOES_ORCAMENTO,
  centavosOrcamento,
  linhaOrcamentoIgual,
  linhaOrcamentoVazia,
  MESES_ORCAMENTO,
  ROTULO_ACAO_ORCAMENTO,
  useOrcamentoDespesas,
} from "../orcamentoRegras";
import { EstadoSemConexao14b, pctFormatado, proporcao } from "./comum-14b";
import "./fin-cel-14b.css";

export default function OrcamentoCelular() {
  const nav = useNavigate();
  const o = useOrcamentoDespesas();
  const [filtrosAberto, setFiltrosAberto] = useEstadoDaTela("orcamento:cel:filtros", false);
  const [catAbertaId, setCatAbertaId] = useEstadoDaTela<string | null>("orcamento:cel:cat", null);
  const idAno = useId();
  const idLoja = useId();
  const idAcao = useId();

  const saida = useSaidaSegura(o.sujas.length > 0);
  const catAberta = catAbertaId ? o.todasCategorias.find((c) => c.id === catAbertaId) ?? null : null;
  const catAbertaLinha = catAberta ? o.atual(catAberta.id) : null;
  const catAbertaItem = catAberta ? o.itens.get(catAberta.id) : undefined;
  const catAbertaSuja = !!(catAberta && o.linhas[catAberta.id] && !linhaOrcamentoIgual(o.linhas[catAberta.id], o.base[catAberta.id] ?? linhaOrcamentoVazia()));

  const fecharCatDescartando = () => {
    if (catAberta) o.descartarCategoria(catAberta.id);
    setCatAbertaId(null);
  };
  const fecharCatComPergunta = useFecharComPergunta(catAbertaSuja, fecharCatDescartando);

  const semRedePausada = (!o.dados.data && o.dados.isPaused && !o.dados.isError) || (!o.plano.data && o.plano.isPaused && !o.plano.isError);
  const pctTotal = o.totaisAno.orcado > 0 ? (o.totaisAno.realizado / o.totaisAno.orcado) * 100 : 0;

  return (
    <div className="fin14-cel">
      <Tela
        nome="financeiro-orcamento"
        topo={
          <Topo
            titulo="Orçamento de despesas"
            subtitulo={`${o.ano} · ${o.nomeLoja}`}
            aoTocarSubtitulo={() => setFiltrosAberto(true)}
            aoVoltar={() => window.history.back()}
            acoes={[
              { rotulo: "Filtrar", icone: Funnel, abre: "dialog", aoTocar: () => setFiltrosAberto(true) },
              {
                rotulo: "Orçado e realizado",
                icone: ChartBar,
                aoTocar: () => void nav({ to: "/relatorios/$grupo/$id", params: { grupo: "financeiro", id: "orcado-realizado" } }),
              },
            ]}
          />
        }
        rodape={
          o.editar && o.sujas.length > 0 && !catAberta ? (
            <RodapeTarefa
              resumo={{ rotulo: "Alterações pendentes", valor: `${o.sujas.length} ${plural(o.sujas.length, "categoria", "categorias")}` }}
              acao={{
                rotulo: `Salvar alterações (${o.sujas.length})`,
                testid: "orc-salvar",
                carregando: o.salvando,
                rotuloCarregando: "Salvando…",
                aoTocar: () => o.salvar(),
              }}
            />
          ) : undefined
        }
      >
        {semRedePausada ? (
          <EstadoSemConexao14b
            aoTentar={() => {
              void o.dados.refetch();
              void o.plano.refetch();
            }}
          />
        ) : o.dados.isLoading || o.plano.isLoading ? (
          <EsqueletoLista linhas={5} />
        ) : o.dados.isError ? (
          <ErroCarregar q={o.dados} oque="o orçamento de despesas" />
        ) : estadoDaLista(o.plano, o.categorias.length === 0) === "erro" ? (
          <ErroCarregar q={o.plano} oque={OQUE.plano} />
        ) : (
          <>
            <div className="fin14-cartao">
              <p className="fin14-cartao-titulo">Orçado em {o.ano}</p>
              <p className="fin14-hero-valor">{brl(o.totaisAno.orcado / 100)}</p>
              <p className="fin14-hero-sub">
                Realizado: {brl(o.totaisAno.realizado / 100)}
                {o.totaisAno.orcado > 0 ? ` · ${pctFormatado(pctTotal, 0)} do orçado` : ""}
              </p>
              {o.totaisAno.orcado > 0 && (
                <div className="fin14-prog-linha">
                  <span className="fin14-trilho">
                    <i className={o.totaisAno.realizado > o.totaisAno.orcado ? "out" : undefined} style={{ ["--p" as string]: proporcao(o.totaisAno.realizado, o.totaisAno.orcado) }} />
                  </span>
                  <span className="fin14-prog-pct">{pctFormatado(pctTotal, 0)}</span>
                </div>
              )}
            </div>

            <BuscaCelular rotulo="Buscar categoria por código ou nome" valor={o.busca} aoMudar={o.setBusca} ditado={<Microfone aoTexto={o.setBusca} />} />

            {o.categorias.length === 0 ? (
              <Empty
                title="Nenhuma categoria de despesa"
                text={o.busca ? "Limpe a busca para consultar outras categorias." : "Cadastre contas de pagamento no plano de contas para orçá-las."}
              />
            ) : (
              <ul className="cel-cartao fin14-prog-lista" aria-label="Categorias do orçamento" data-testid="orc-grade">
                {o.categorias.map((c) => {
                  const l = o.atual(c.id);
                  const it = o.itens.get(c.id);
                  const total = l.meses.reduce((s, m) => s + centavosOrcamento(m), 0);
                  const real = (it?.realizado_centavos ?? []).reduce((s, v) => s + v, 0);
                  const alterada = !!o.linhas[c.id] && !linhaOrcamentoIgual(o.linhas[c.id], o.base[c.id] ?? linhaOrcamentoVazia());
                  const estourou = total > 0 && real > total;
                  const pct = total > 0 ? Math.round((real / total) * 100) : 0; // guarda-arred: % inteiro
                  return (
                    <li key={c.id} className={`fin14-prog-item${alterada ? " fin14-orc-alterada" : ""}`} style={{ padding: 0 }} data-testid={`orc-linha-${c.codigo}`}>
                      <button type="button" className="fin14-prog-bt" aria-haspopup="dialog" onClick={() => setCatAbertaId(c.id)}>
                        <div className="fin14-prog-topo">
                          <span className="fin14-prog-nome">
                            <b>{c.codigo}</b> {c.nome}
                          </span>
                          <span className="fin14-prog-val">{brl(total / 100)}</span>
                        </div>
                        {(total > 0 || real > 0) && (
                          <div className="fin14-prog-linha">
                            <span className="fin14-trilho">
                              <i className={estourou ? "out" : undefined} style={{ ["--p" as string]: proporcao(real, total || real) }} />
                            </span>
                            <span className="fin14-prog-pct">{total > 0 ? `${pct} %` : "Sem limite"}</span>
                          </div>
                        )}
                        <div className="fin14-prog-sub">
                          <span>
                            {real > 0 ? `real. ${mv(real / 100)}` : "Sem realizado"}
                            {estourou ? " · Acima do orçamento" : ""}
                          </span>
                          <span>Ao exceder: {ROTULO_ACAO_ORCAMENTO[l.acao] ?? l.acao}</span>
                        </div>
                      </button>
                    </li>
                  );
                })}
              </ul>
            )}

            <Recolhivel titulo="Como o orçamento funciona" classe="fin14-rec">
              <p className="fin14-mudo">
                O realizado é calculado pelas contas a pagar na data de competência. Em Avisar, a conta a pagar exibe o gasto atual e permite salvar; em Parar, exige permissão de exceção com motivo.
              </p>
            </Recolhivel>
          </>
        )}
        {saida.node}
      </Tela>

      <FolhaDeFiltros
        aberta={filtrosAberto}
        titulo="Filtrar orçamento"
        onFechar={() => setFiltrosAberto(false)}
        onLimpar={() => {
          o.setAno(new Date().getFullYear());
          o.setLoja("geral");
          o.setBusca("");
        }}
        onAplicar={() => setFiltrosAberto(false)}
        rotuloAplicar="Aplicar"
      >
        <div className="fin14-stack">
          <div className="fin14-campo">
            <label htmlFor={idAno}>Ano</label>
            <select id={idAno} value={String(o.ano)} onChange={(e) => o.setAno(Number(e.target.value))} data-testid="orc-ano">
              {o.anos.map((a) => (
                <option key={a} value={String(a)}>
                  {a}
                </option>
              ))}
            </select>
          </div>
          <div className="fin14-campo">
            <label htmlFor={idLoja}>Orçamento de</label>
            <select id={idLoja} value={o.loja} onChange={(e) => o.setLoja(e.target.value)} data-testid="orc-loja">
              <option value="geral">Todas as lojas (geral)</option>
              {(o.me.data?.lojas ?? []).map((l) => (
                <option key={l.id} value={l.id}>
                  {l.nome}
                </option>
              ))}
            </select>
          </div>
        </div>
      </FolhaDeFiltros>

      {catAberta && catAbertaLinha && (
        <>
          <Folha
            aberta
            titulo={`${catAberta.codigo} · ${catAberta.nome}`}
            onFechar={catAbertaSuja ? fecharCatComPergunta.pedir : () => setCatAbertaId(null)}
            testid="folha-orcamento-categoria"
            rodape={
              o.editar ? (
                <>
                  <Button type="button" className="cel-bt alto" onClick={catAbertaSuja ? fecharCatComPergunta.pedir : () => setCatAbertaId(null)}>
                    Fechar
                  </Button>
                  <Button
                    type="button"
                    className="cel-bt primary alto"
                    disabled={o.salvando || o.sujas.length === 0}
                    carregando={o.salvando}
                    onClick={async () => {
                      if (await o.salvar()) setCatAbertaId(null);
                    }}
                    data-testid="orc-salvar"
                  >
                    Salvar orçamento
                  </Button>
                </>
              ) : (
                <Button type="button" className="cel-bt alto largo" onClick={() => setCatAbertaId(null)}>
                  Fechar
                </Button>
              )
            }
          >
            <span ref={fecharCatComPergunta.ref} hidden />
            <div className="fin14-stack">
              <div className="fin14-campo">
                <label htmlFor={idAcao}>Ao exceder o orçamento</label>
                <select
                  id={idAcao}
                  value={catAbertaLinha.acao}
                  disabled={!o.editar}
                  onChange={(e) => o.mudar(catAberta.id, (x) => ({ ...x, acao: e.target.value }))}
                  data-testid={`orc-acao-${catAberta.codigo}`}
                >
                  {ACOES_ORCAMENTO.map((a) => (
                    <option key={a.value} value={a.value}>
                      {a.label}
                    </option>
                  ))}
                </select>
              </div>

              {o.editar && (
                <Button
                  type="button"
                  className="cel-bt largo"
                  disabled={!catAbertaLinha.meses.some((v) => centavosOrcamento(v))}
                  onClick={() => o.mudar(catAberta.id, (x) => ({ ...x, meses: x.meses.map(() => x.meses.find((v) => centavosOrcamento(v)) ?? "") }))}
                >
                  Repetir em todos os meses
                </Button>
              )}

              <div className="fin14-par">
                {MESES_ORCAMENTO.map((m, i) => {
                  const orc = centavosOrcamento(catAbertaLinha.meses[i]);
                  const r = catAbertaItem?.realizado_centavos[i] ?? 0;
                  const idMes = `orc-cel-${catAberta.id}-${i}`;
                  return (
                    <div className="fin14-orc-mes" key={m}>
                      <label htmlFor={idMes}>{m}</label>
                      <input
                        id={idMes}
                        inputMode="decimal"
                        value={catAbertaLinha.meses[i]}
                        placeholder="0,00"
                        disabled={!o.editar}
                        onChange={(e) =>
                          o.mudar(catAberta.id, (x) => ({
                            ...x,
                            meses: x.meses.map((v, j) => (j === i ? e.target.value : v)),
                          }))
                        }
                        onBlur={() =>
                          o.mudar(catAberta.id, (x) => ({
                            ...x,
                            meses: x.meses.map((v, j) => (j === i && centavosOrcamento(v) ? n2(centavosOrcamento(v) / 100) : j === i ? "" : v)),
                          }))
                        }
                        aria-label={`${catAberta.nome}: orçado de ${m}`}
                        data-testid={`orc-${catAberta.codigo}-${i + 1}`}
                      />
                      {r > 0 && <small className={orc > 0 && r > orc ? "estoura" : ""}>real. {mv(r / 100)}</small>}
                    </div>
                  );
                })}
              </div>

              <div className="fin14-folha-tot">
                <span>Total do ano</span>
                <strong>{brl(catAbertaLinha.meses.reduce((s, m) => s + centavosOrcamento(m), 0) / 100)}</strong>
              </div>
            </div>
          </Folha>
          {fecharCatComPergunta.node}
        </>
      )}
    </div>
  );
}
