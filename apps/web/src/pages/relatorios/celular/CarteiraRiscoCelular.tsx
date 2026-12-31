// Carteira em risco no celular (CEL-16A): destaque de valor em risco, pílulas de nível, cartões semânticos e folha de filtros.
import {
  ArrowUpRight,
  ArrowsClockwise,
  ArrowsDownUp,
  DotsThreeVertical,
  Funnel,
  MagnifyingGlass,
  Printer,
  WhatsappLogo,
} from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { fmtDiaISO as data } from "../../../lib/datas";
import { msgErroLeitura } from "../../../lib/erro";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { linkWhatsApp, temWhatsApp } from "../../../lib/whatsapp";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { AvisoAtualizar, ErroApoio } from "../../../ui/ErroCarregar";
import { CarregarMais } from "../../../ui/ListaCartoes";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Select } from "../../../ui/ui";
import { AgendarRetorno } from "../../agenda/AgendarRetorno";
import { EstadoSemConexao14b } from "../../financeiro/celular/comum-14b";
import {
  COLUNAS_CARTEIRA,
  decimalCarteira,
  MENSAGEM_WHATSAPP_CARTEIRA,
  NIVEIS_CARTEIRA,
  PADRAO_CARTEIRA,
  useCarteiraRisco,
} from "../carteiraRiscoRegras";
import "./relatorios-celular.css";

export default function CarteiraRiscoCelular() {
  const nav = useNavigate();
  const s = useCarteiraRisco();
  const [filtrosAbertos, setFiltrosAbertos] = useEstadoDaTela("rel:carteira:cel:filtros", false);
  const [maisAberto, setMaisAberto] = useEstadoDaTela("rel:carteira:cel:mais", false);
  const [ordenarAberto, setOrdenarAberto] = useEstadoDaTela("rel:carteira:cel:ordenar", false);
  const [rascunho, setRascunho] = useEstadoDaTela("rel:carteira:cel:rascunho", s.filtros);

  const abrirFiltros = () => {
    setRascunho(s.filtros);
    setFiltrosAbertos(true);
  };

  const filtrosAtivos =
    (s.filtros.loja_id !== "todas" ? 1 : 0) +
    (s.filtros.vendedor_id ? 1 : 0) +
    (s.filtros.nivel ? 1 : 0);

  const nomeLoja = s.filtros.loja_id === "todas"
    ? "Todas as lojas"
    : (s.lojas.data ?? []).find((l) => l.id === s.filtros.loja_id)?.nome ?? "Loja";
  const subtitulo = s.filtros.nivel ? `${nomeLoja} · ${NIVEIS_CARTEIRA[s.filtros.nivel]?.rotulo ?? s.filtros.nivel}` : nomeLoja;

  const semRedePausada = !s.r && s.resultado.isPaused && !s.resultado.isError;
  const podeRefazer = s.can("vendas.vendas.criar");

  const acoesMais: AcaoDaFolha[] = [
    { rotulo: "Ordenar lista", icone: ArrowsDownUp, aoTocar: () => setOrdenarAberto(true) },
    ...(s.r?.impressao_controlada
      ? [{ rotulo: "Imprimir / salvar PDF", icone: Printer, desabilitada: !s.r.total, aoTocar: s.sair }]
      : []),
  ];

  const opcoesNivel = [
    { valor: "", rotulo: "Todos", quantidade: s.resumo ? s.resumo.atencao + s.resumo.risco + s.resumo.perdido : undefined },
    ...Object.entries(NIVEIS_CARTEIRA).map(([id, n]) => ({
      valor: id,
      rotulo: n.rotulo,
      quantidade: s.resumo ? s.resumo[id as "atencao" | "risco" | "perdido"] : undefined,
    })),
  ];

  return (
    <div className="rel-raiz rel16-cel">
      {s.exportacaoNode}
      {s.marca(s.r?.impressao_controlada)}

      <Tela
        nome="relatorio-carteira-risco"
        topo={
          <Topo
            titulo="Carteira em risco"
            subtitulo={subtitulo}
            aoTocarSubtitulo={abrirFiltros}
            aoVoltar={() => window.history.back()}
            acoes={[
              { rotulo: "Filtrar", icone: Funnel, selo: filtrosAtivos || undefined, abre: "dialog", aoTocar: abrirFiltros },
              { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) },
            ]}
          />
        }
        rodape={
          s.r?.impressao_controlada ? (
            <RodapeTarefa
              acao={{
                rotulo: "Imprimir",
                icone: Printer,
                desabilitado: !s.r.total,
                testid: "rel-imprimir",
                aoTocar: s.sair,
              }}
            />
          ) : undefined
        }
      >
        <div className="fin14-stack">
          <ErroApoio consultas={[[s.lojas, OQUE.lojas], [s.vendedores, OQUE.vendedores]]} />

          <Pilulas
            rotulo="Nível de risco"
            valor={s.filtros.nivel}
            aoEscolher={(v) => s.setFiltros((f) => ({ ...f, nivel: v }))}
            opcoes={opcoesNivel}
          />

          {semRedePausada ? (
            <EstadoSemConexao14b aoTentar={() => void s.resultado.refetch()} />
          ) : s.resultado.isLoading ? (
            <EsqueletoLista linhas={6} />
          ) : s.resultado.isError && !s.r ? (
            <Empty
              icon={<MagnifyingGlass className="ic" />}
              title="Não foi possível carregar a carteira"
              text={msgErroLeitura(s.resultado.error, "Tente novamente.")}
              action={<button type="button" className="btn" onClick={() => void s.resultado.refetch()}>Tentar novamente</button>}
            />
          ) : s.r && s.resumo && (s.r.total === 0 ? (
            <Empty
              icon={<MagnifyingGlass className="ic" />}
              title="Nenhum cliente fora do ritmo"
              text="Nenhum cliente com ao menos duas compras excedeu 1,5 vez o intervalo habitual neste filtro."
            />
          ) : (
            <>
              <div className="fin14-stack" data-testid="rel-cartoes">
                <div className="fin14-cartao">
                  <p className="fin14-cartao-titulo">Valor em risco</p>
                  <p className="fin14-hero-valor">{brl(s.resumo.valor_em_risco)}</p>
                  <p className="fin14-hero-sub">Ticket médio multiplicado pelas compras esperadas</p>
                </div>
                <div className="fin14-kpis">
                  <div className="fin14-kpi">
                    <span>Em atenção</span>
                    <strong>{s.resumo.atencao}</strong>
                    <small>1,5 vez o ciclo</small>
                  </div>
                  <div className="fin14-kpi">
                    <span>Em risco</span>
                    <strong>{s.resumo.risco}</strong>
                    <small>2 vezes o ciclo</small>
                  </div>
                  <div className="fin14-kpi" data-tom={s.resumo.perdido > 0 ? "perigo" : undefined}>
                    <span>Perdidos</span>
                    <strong>{s.resumo.perdido}</strong>
                    <small>3 vezes o ciclo ou mais de 180 dias</small>
                  </div>
                </div>
              </div>

              <div className="rel16-meta">
                <span>Ordenado por {COLUNAS_CARTEIRA.find((c) => c.id === s.ordem.campo)?.label.toLowerCase()}</span>
                <span>Mostrando {s.itens.length} de {s.r.total}</span>
              </div>

              <table aria-label="Carteira em risco" className="rel16-tabela-cards" data-testid="carteira-tabela">
                <thead>
                  <tr>
                    {COLUNAS_CARTEIRA.map((c) => <th key={c.id}>{c.label}</th>)}
                  </tr>
                </thead>
                <tbody>
                  {s.itens.map((it) => {
                    const n = NIVEIS_CARTEIRA[it.nivel] ?? NIVEIS_CARTEIRA.atencao;
                    const refazendo = s.refazer.isPending && s.refazer.variables === it.ultima_venda_id;
                    return (
                      <tr key={it.cliente_id}>
                        <td data-label="Cliente" className="rel16-cel-principal">
                          <strong>{it.cliente}</strong>
                          {(it.loja || it.vendedor) && <small>{[it.loja, it.vendedor].filter(Boolean).join(" · ")}</small>}
                        </td>
                        <td data-label="Nível">
                          <span className="rel16-val">
                            <span className={`status ${n.classe}`}>{n.rotulo}</span>
                            <small>{decimalCarteira(it.razao, 1)} vezes o ciclo</small>
                          </span>
                        </td>
                        <td data-label="Última compra">
                          <span className="rel16-val">
                            {data(it.ultima_compra)}
                            <small>há {it.dias} dias · {it.compras} compras</small>
                          </span>
                        </td>
                        <td data-label="Ciclo típico">
                          <span className="rel16-val">
                            A cada {decimalCarteira(it.ciclo_dias)} dias
                            <small>Ticket médio {brl(it.ticket)}</small>
                          </span>
                        </td>
                        <td data-label="Valor em risco">
                          <strong className="rel16-val">{brl(it.valor_em_risco)}</strong>
                        </td>
                        <td data-label="Ações" className="rel16-cel-acoes">
                          <div className="rel16-acoes-wrap rel-noprint">
                            <AgendarRetorno cliente={{ id: it.cliente_id, nome: it.cliente }} className="btn" rotulo="Agendar retorno" />
                            {podeRefazer && (
                              <button
                                type="button"
                                className="btn"
                                disabled={refazendo}
                                onClick={() => s.refazer.mutate(it.ultima_venda_id)}
                                data-testid="refazer-pedido"
                              >
                                <ArrowsClockwise className="ic" />
                                {refazendo ? "Refazendo…" : "Refazer pedido"}
                              </button>
                            )}
                            {temWhatsApp(it.celular) && (
                              <a className="btn" href={linkWhatsApp(it.celular, MENSAGEM_WHATSAPP_CARTEIRA)} target="_blank" rel="noopener noreferrer">
                                <WhatsappLogo className="ic" />
                                WhatsApp
                              </a>
                            )}
                            <Link className="btn" to="/cadastros/clientes/$id" params={{ id: it.cliente_id }}>
                              <ArrowUpRight className="ic" />
                              Abrir cliente
                            </Link>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>

              {s.noLimite ? (
                <p className="rel-aviso" role="status" data-testid="carteira-limite">
                  {msgErroLeitura(s.resultado.error, "A tela atingiu o limite de linhas.")}
                </p>
              ) : (
                <>
                  <AvisoAtualizar q={s.resultado} />
                  <CarregarMais lista={s.resultado} carregados={s.itens.length} />
                </>
              )}
            </>
          ))}
        </div>
      </Tela>

      <Folha
        aberta={filtrosAbertos}
        titulo="Filtrar carteira em risco"
        onFechar={() => setFiltrosAbertos(false)}
        rodape={
          <>
            <Button type="button" className="cel-bt alto" onClick={() => { setRascunho(PADRAO_CARTEIRA); s.setFiltros(PADRAO_CARTEIRA); setFiltrosAbertos(false); }}>
              Limpar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={() => { s.setFiltros(rascunho); setFiltrosAbertos(false); }}>
              Aplicar filtros
            </Button>
          </>
        }
      >
        <div className="rel16-folha-stack">
          <Field label="Loja">
            <Select
              value={rascunho.loja_id}
              onChange={(e) => setRascunho({ ...rascunho, loja_id: e.target.value })}
              options={[{ value: "todas", label: "Todas as lojas" }, ...(s.lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]}
            />
          </Field>
          <Field label="Vendedor">
            <SelectBusca
              value={rascunho.vendedor_id}
              onChange={(e) => setRascunho({ ...rascunho, vendedor_id: e.target.value })}
              placeholder="Todos"
              options={(s.vendedores.data?.items ?? []).map((v) => ({ value: v.id, label: v.nome }))}
            />
          </Field>
          <div className="fin14-grupo">
            <span className="fin14-rotulo" aria-hidden="true">Nível</span>
            <Pilulas
              rotulo="Nível"
              valor={rascunho.nivel}
              aoEscolher={(v) => setRascunho({ ...rascunho, nivel: v })}
              opcoes={[{ valor: "", rotulo: "Todos" }, ...Object.entries(NIVEIS_CARTEIRA).map(([id, n]) => ({ valor: id, rotulo: n.rotulo }))]}
            />
          </div>
        </div>
      </Folha>

      <Folha aberta={ordenarAberto} titulo="Ordenar carteira" onFechar={() => setOrdenarAberto(false)}>
        <ul className="cel-acoes">
          {COLUNAS_CARTEIRA.filter((c) => c.id !== "acoes").map((c) => (
            <li key={c.id}>
              <button
                type="button"
                onClick={() => {
                  s.setOrdem({ campo: c.id, ordem: s.ordem.campo === c.id && s.ordem.ordem === "desc" ? "asc" : "desc" });
                  setOrdenarAberto(false);
                }}
              >
                <span>
                  {c.label}
                  {s.ordem.campo === c.id && <small>{s.ordem.ordem === "desc" ? "Maior para menor" : "Menor para maior"}</small>}
                </span>
              </button>
            </li>
          ))}
        </ul>
      </Folha>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      <Folha
        aberta={!!s.refeita}
        titulo="Orçamento criado"
        onFechar={() => s.setRefeita(null)}
        rodape={
          <>
            <Button type="button" className="cel-bt alto" onClick={() => s.setRefeita(null)}>
              Fechar
            </Button>
            <Button
              type="button"
              className="cel-bt primary alto"
              data-testid="abrir-recompra"
              onClick={() => {
                if (s.refeita) void nav({ to: "/orcamentos/$id", params: { id: s.refeita.pedido.id } });
              }}
            >
              Abrir o orçamento
            </Button>
          </>
        }
      >
        {s.refeita && (
          <div className="fin14-stack" data-testid="recompra-resumo">
            <p className="fin14-mudo">
              O orçamento (rascunho, sem baixa de estoque) foi criado a partir da última venda, com os preços de hoje
              {s.refeita.precos_atualizados ? ` (${s.refeita.precos_atualizados} ${s.refeita.precos_atualizados === 1 ? "preço alterado" : "preços alterados"})` : ""}.
              Total: <b>{brl(s.refeita.pedido.total)}</b>.
            </p>
            {s.refeita.avisos.length > 0 && (
              <div className="fin14-banner">
                <b>Estoque insuficiente na loja</b>
                <ul className="rel16-texto-alt">
                  {s.refeita.avisos.map((a) => (
                    <li key={a.item_id}>{a.nome}: pedido {decimalCarteira(a.necessario, 3)}, saldo {decimalCarteira(a.saldo, 3)}</li>
                  ))}
                </ul>
              </div>
            )}
            {s.refeita.removidos.length > 0 && (
              <div className="fin14-banner">
                <b>Não incluídos (não são mais vendidos)</b>
                <ul className="rel16-texto-alt">
                  {s.refeita.removidos.map((n) => <li key={n}>{n}</li>)}
                </ul>
              </div>
            )}
          </div>
        )}
      </Folha>
    </div>
  );
}
