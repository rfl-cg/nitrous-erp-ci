// Exportar remessa de boletos no celular (CEL-14B): assistente em etapas (`Passos`) com filtros,
// seleção de boletos, arquivo gerado e histórico de remessas.
import { CheckCircle, DownloadSimple } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, dataHoraBR, plural } from "../../../lib/format";
import { useSaidaSegura } from "../../../lib/saida-segura";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Linha } from "../../../ui/celular/Linha";
import { Passos } from "../../../ui/celular/Passos";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../../ui/ErroCarregar";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty } from "../../../ui/ui";
import { AvisoHomologacao, BancosCompativeis, MOVIMENTO, SITUACAO_BOLETO } from "../boletoComum";
import { movimentoDeBoleto, resumoBuscaRemessa, SITUACOES_REMESSA, useBoletoRemessa } from "../boletosRegras";
import { contasDoPlano, dataBRd, EntidadeEscolhida, OQUE } from "../comum";
import { EstadoSemConexao14b, tomDaCor } from "./comum-14b";
import "./fin-cel-14b.css";

export default function BoletoRemessaCelular() {
  const nav = useNavigate();
  const [maisFiltros, setMaisFiltros] = useEstadoDaTela("remessa:cel:mais-filtros", false);
  const r = useBoletoRemessa({ carregarPlano: maisFiltros });
  const saida = useSaidaSegura(r.passo === 2 && r.sel.length > 0);
  const idSit = useId();
  const idForma = useId();
  const idDe = useId();
  const idAte = useId();
  const idCompDe = useId();
  const idCompAte = useId();
  const idPlano = useId();
  const idValDe = useId();
  const idValAte = useId();

  // Etapa 3 (arquivo gerado) fica fora de Passos: voltar sai do fluxo em vez de regerar a mesma remessa
  if (r.passo === 3 && r.gerada) {
    const gerada = r.gerada;
    return (
      <div className="fin14-cel">
        <Tela
          nome="boletos-remessa-gerada"
          topo={<Topo titulo="Remessa gerada" subtitulo={`Remessa nº ${gerada.numero}`} aoVoltar={() => void nav({ to: "/financeiro/boletos" })} />}
          rodape={
            <RodapeTarefa
              secundaria={{ rotulo: "Nova remessa", aoTocar: r.novaRemessa }}
              acao={{
                rotulo: "Ver boletos",
                aoTocar: () => {
                  void nav({ to: "/financeiro/boletos" });
                },
              }}
            />
          }
        >
          <AvisoHomologacao texto={gerada.aviso} />
          <div className="fin14-arq-box">
            <div className="fin14-arq-topo">
              <CheckCircle weight="fill" aria-hidden="true" />
              <div>
                <b data-testid="remessa-arquivo">{gerada.arquivo_nome}</b>
                <small>
                  {gerada.banco_nome} · {gerada.formato.replace("cnab", "CNAB ")} · {gerada.quantidade} {plural(gerada.quantidade, "boleto", "boletos")} · {brl(gerada.valor_total)}
                </small>
              </div>
            </div>
            <Button className="cel-bt primary largo" onClick={() => void r.baixarRemessa(gerada.id)} disabled={r.baixando} data-testid="remessa-baixar">
              <DownloadSimple aria-hidden="true" />
              Baixar arquivo
            </Button>
          </div>
          <p className="fin14-mudo">Os boletos novos passam a Enviado ao gerar o arquivo; o banco confirma ou rejeita no arquivo de retorno.</p>
          <Secao titulo="Boletos incluídos" resumo={`${gerada.itens.length} ${plural(gerada.itens.length, "boleto", "boletos")}`}>
            <ul className="cel-cartao cel-lista" aria-label="Boletos incluídos na remessa">
              {gerada.itens.map((i) => (
                <Linha
                  key={i.boleto_id}
                  titulo={i.cliente || `Boleto nº ${i.nosso_numero}`}
                  secundaria={`Boleto nº ${i.nosso_numero} · ${MOVIMENTO[i.movimento]}`}
                  valor={brl(i.valor)}
                />
              ))}
            </ul>
          </Secao>
        </Tela>
      </div>
    );
  }

  const passoIdx = r.passo === 2 ? 1 : 0;
  const faltaPasso1 = !r.form.forma
    ? {
        texto: "Selecione a forma de pagamento",
        ir: () => {
          r.setErro("Selecione a forma de pagamento dos boletos.");
          document.getElementById(idForma)?.focus();
        },
      }
    : !r.form.de || !r.form.ate
      ? {
          texto: "Informe o período de vencimento",
          ir: () => {
            r.setErro("Informe o período de vencimento.");
            document.getElementById(!r.form.de ? idDe : idAte)?.focus();
          },
        }
      : null;

  const faltaPasso2 =
    r.sel.length === 0
      ? {
          texto: "Selecione ao menos um boleto",
          ir: () => {
            document.getElementById("remessa-lista-boletos")?.scrollIntoView({ behavior: "smooth", block: "start" });
          },
        }
      : null;

  const semRedeLista = !r.lista.data && r.lista.isPaused && !r.lista.isError;
  const erroHist = estadoDaLista(r.historico, false) === "erro";

  return (
    <div className="fin14-cel">
      <Passos
        nome="boletos-remessa"
        titulo="Exportar remessa"
        atual={passoIdx}
        aoMudar={(idx) => {
          if (idx === 1) {
            if (!r.buscar()) return;
          } else {
            r.setPasso(1);
          }
        }}
        aoVoltar={() => void nav({ to: "/financeiro/boletos" })}
        aoConcluir={r.gerar}
        rotuloConcluir="Gerar arquivo"
        testidConcluir="remessa-gerar"
        rotuloContinuar="Buscar boletos"
        salvando={r.ocupado}
        rotuloSalvando="Gerando…"
        resumo={passoIdx === 1 ? { rotulo: `${r.marcados.length} ${plural(r.marcados.length, "boleto marcado", "boletos marcados")}`, valor: brl(r.total) } : undefined}
        saida={saida}
        passos={[
          {
            id: "filtros",
            titulo: "Filtre os boletos",
            falta: faltaPasso1,
            conteudo: (
              <div className="fin14-stack">
                {r.formas.isError && r.formas.dataUpdatedAt === 0 ? (
                  <ErroCarregar q={r.formas} oque="as formas de pagamento" />
                ) : (
                  r.formas.data.length === 0 &&
                  !r.formas.isLoading && (
                    <Empty
                      title="Nenhuma forma de pagamento emite boletos"
                      text="Em Financeiro › Contas, plano e categorias › Formas de pagamento, ative “Emitir boletos” numa forma de modalidade Boleto e configure o banco."
                    />
                  )
                )}

                <div className="fin14-cartao">
                  <div className="fin14-campo">
                    <label htmlFor={idForma}>Forma de pagamento *</label>
                    <select id={idForma} value={r.form.forma} onChange={(e) => r.setForm({ ...r.form, forma: e.target.value })} data-testid="remessa-forma">
                      <option value="">Selecione</option>
                      {r.formas.data.map((f) => (
                        <option key={f.id} value={f.id}>
                          {f.nome}
                        </option>
                      ))}
                    </select>
                    {r.erro && !r.form.forma && (
                      <p className="fin14-erro" role="alert">
                        {r.erro}
                      </p>
                    )}
                  </div>

                  <div className="fin14-campo">
                    <label htmlFor={idSit}>Situação do boleto</label>
                    <select id={idSit} value={r.form.situacao} onChange={(e) => r.setForm({ ...r.form, situacao: e.target.value })} data-testid="remessa-situacao">
                      {SITUACOES_REMESSA.map((s) => (
                        <option key={s.value || "todas"} value={s.value}>
                          {s.label}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="fin14-par">
                    <div className="fin14-campo">
                      <label htmlFor={idDe}>Vencimento de *</label>
                      <input id={idDe} type="date" value={r.form.de} onChange={(e) => r.setForm({ ...r.form, de: e.target.value })} data-testid="remessa-de" />
                    </div>
                    <div className="fin14-campo">
                      <label htmlFor={idAte}>Vencimento até *</label>
                      <input id={idAte} type="date" value={r.form.ate} onChange={(e) => r.setForm({ ...r.form, ate: e.target.value })} data-testid="remessa-ate" />
                    </div>
                  </div>
                  {r.erro && r.form.forma && (
                    <p className="fin14-erro" role="alert">
                      {r.erro}
                    </p>
                  )}

                  <div className="fin14-grupo" role="group" aria-label="Cliente">
                    <span className="fin14-rotulo">Cliente</span>
                    <EntidadeEscolhida
                      tipo="cliente"
                      escolhida={r.form.clienteId ? { nome: r.form.clienteNome } : null}
                      onPick={(p) => r.setForm({ ...r.form, clienteId: p.id, clienteNome: p.nome })}
                      onLimpar={() => r.setForm({ ...r.form, clienteId: "", clienteNome: "" })}
                      rotulo="Limpar cliente"
                    />
                  </div>
                </div>

                <Recolhivel titulo="Mais filtros" classe="fin14-rec" aberta={maisFiltros} aoAlternar={setMaisFiltros}>
                  <div className="fin14-stack">
                    <ErroApoio consultas={[[r.plano, OQUE.plano]]} />
                    <div className="fin14-par">
                      <div className="fin14-campo">
                        <label htmlFor={idCompDe}>Competência de</label>
                        <input id={idCompDe} type="date" value={r.form.compDe} onChange={(e) => r.setForm({ ...r.form, compDe: e.target.value })} />
                      </div>
                      <div className="fin14-campo">
                        <label htmlFor={idCompAte}>Competência até</label>
                        <input id={idCompAte} type="date" value={r.form.compAte} onChange={(e) => r.setForm({ ...r.form, compAte: e.target.value })} />
                      </div>
                    </div>
                    <div className="fin14-campo">
                      <label htmlFor={idPlano}>Plano de contas</label>
                      <SelectBusca
                        id={idPlano}
                        value={r.form.plano}
                        onChange={(e) => r.setForm({ ...r.form, plano: e.target.value })}
                        placeholder="Todos"
                        options={contasDoPlano(r.plano.data, "receber").map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))}
                      />
                    </div>
                    <div className="fin14-par">
                      <div className="fin14-campo">
                        <label htmlFor={idValDe}>Valor mínimo</label>
                        <input id={idValDe} inputMode="decimal" placeholder="0,00" value={r.form.valorDe} onChange={(e) => r.setForm({ ...r.form, valorDe: e.target.value })} />
                      </div>
                      <div className="fin14-campo">
                        <label htmlFor={idValAte}>Valor máximo</label>
                        <input id={idValAte} inputMode="decimal" placeholder="Sem limite" value={r.form.valorAte} onChange={(e) => r.setForm({ ...r.form, valorAte: e.target.value })} />
                      </div>
                    </div>
                    <Button type="button" className="cel-bt largo" onClick={r.limparFiltros}>
                      Limpar filtros
                    </Button>
                  </div>
                </Recolhivel>

                {(erroHist || (r.historico.data?.items.length ?? 0) > 0) && (
                  <Secao titulo="Remessas geradas">
                    {erroHist || !r.historico.data ? (
                      <ErroCarregar q={r.historico} oque="as remessas geradas" />
                    ) : (
                      <ul className="cel-cartao cel-lista" aria-label="Remessas geradas">
                        {r.historico.data.items.map((item) => (
                          <Linha
                            key={item.id}
                            testid="linha-remessa-gerada"
                            titulo={`Remessa nº ${item.numero} · ${item.arquivo_nome}`}
                            secundaria={`${item.forma_nome} · ${dataHoraBR(item.criado_em)} · ${item.quantidade} ${plural(item.quantidade, "boleto", "boletos")}`}
                            valor={brl(item.valor_total)}
                            situacao={{ texto: "Baixar", tom: "info", icone: DownloadSimple }}
                            aoTocar={() => {
                              if (!r.baixando) void r.baixarRemessa(item.id);
                            }}
                          />
                        ))}
                      </ul>
                    )}
                  </Secao>
                )}

                <Recolhivel titulo="Como funciona a remessa" classe="fin14-rec">
                  <div className="fin14-stack">
                    <p className="fin14-mudo">Remessa é o arquivo com os dados dos boletos para registro no banco (CNAB 240 e CNAB 400).</p>
                    <p className="fin14-mudo">
                      <BancosCompativeis />
                    </p>
                  </div>
                </Recolhivel>
              </div>
            ),
          },
          {
            id: "selecao",
            titulo: "Marque e gere o arquivo",
            falta: faltaPasso2,
            conteudo: (
              <div className="fin14-stack" id="remessa-lista-boletos">
                <p className="fin14-mudo">
                  {r.lista.isLoading
                    ? "Buscando boletos…"
                    : estadoDaLista(r.lista, false) === "erro"
                      ? "A busca dos boletos falhou."
                      : resumoBuscaRemessa(r.itens.length, r.elegiveis.length)}
                </p>

                {semRedeLista ? (
                  <EstadoSemConexao14b aoTentar={() => void r.lista.refetch()} />
                ) : (
                  <CorpoDaLista
                    q={r.lista}
                    oque="os boletos"
                    carregando={<EsqueletoLista />}
                    vazio={r.itens.length === 0 ? <Empty title="Nenhum boleto com esses filtros" text="Volte e altere a situação, a forma de pagamento ou o período de vencimento." /> : null}
                  >
                    <>
                      {r.elegiveis.length > 0 && (
                        <div className="fin14-cartao">
                          <label className="fin14-campo-check">
                            <input
                              type="checkbox"
                              checked={r.elegiveis.length > 0 && r.sel.length === r.elegiveis.length}
                              onChange={(e) => r.setSel(e.target.checked ? r.elegiveis.map((b) => b.id) : [])}
                              data-testid="remessa-marcar-todos"
                            />
                            <span>
                              Marcar todos os elegíveis ({r.elegiveis.length})
                            </span>
                          </label>
                          <div className="fin14-folha-tot">
                            <span>Total da remessa</span>
                            <strong data-testid="remessa-total">{brl(r.total)}</strong>
                          </div>
                        </div>
                      )}

                      <ul className="cel-cartao cel-lista" aria-label="Boletos da remessa">
                        {r.itens.map((b) => {
                          const mov = movimentoDeBoleto(b);
                          const marcado = r.sel.includes(b.id);
                          const sit = SITUACAO_BOLETO[b.situacao] ?? { rotulo: b.situacao, cor: "cinza" };
                          return (
                            <li key={b.id} className="fin14-check-linha" data-testid="linha-remessa">
                              <label className="fin14-check-alvo">
                                <input
                                  type="checkbox"
                                  className="fin14-check"
                                  disabled={!mov}
                                  aria-label={`Marcar boleto ${b.nosso_numero}`}
                                  checked={marcado}
                                  onChange={(e) => r.setSel(e.target.checked ? [...r.sel, b.id] : r.sel.filter((x) => x !== b.id))}
                                />
                              </label>
                              <div className="fin14-check-texto">
                                <div className="fin14-check-topo">
                                  <strong>{b.entidade_nome || `Boleto nº ${b.nosso_numero}`}</strong>
                                  <span>{brl(b.valor)}</span>
                                </div>
                                <span className="fin14-check-sub">
                                  Boleto nº {b.nosso_numero} · Vencimento {dataBRd(b.vencimento)}
                                </span>
                                <span className="fin14-check-sub">
                                  <span className="cel-situacao" data-tom={tomDaCor(sit.cor)}>
                                    {sit.rotulo}
                                  </span>
                                  {" · "}
                                  {mov ? MOVIMENTO[mov] : "Nada a enviar"}
                                </span>
                              </div>
                            </li>
                          );
                        })}
                      </ul>
                    </>
                  </CorpoDaLista>
                )}
              </div>
            ),
          },
        ]}
      />
      {saida.node}
    </div>
  );
}
