// A venda e o orçamento no celular (CEL-06, desenho `venda`): o cliente, os produtos, os totais e o pagamento à vista; o
// resto em seções que se abrem. Uma ação preenchida no pé e as demais em «Mais ações». As ações, as perguntas e os blocos
// são os da tela do computador (`../Ver.tsx`).
import { CaretDown, Check, DotsThreeVertical, PaperPlaneTilt, PencilSimple, PhoneCall, SealCheck, ShoppingCart } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useRouter, useRouterState } from "@tanstack/react-router";
import { lazy, Suspense, useState, type ReactNode } from "react";
import { rotuloDia } from "../../../lib/datas";
import { brl, dataHoraBR } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { n2, parseNum } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { lerSuporte } from "../../../lib/suporte";
import { api, useCan } from "../../../lib/session";
import { Anexos } from "../../../ui/Anexos";
import { AprovacaoCaixa, useSituacaoDaAlcada } from "../../../ui/AprovacaoCaixa";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { Button, Empty, Spinner } from "../../../ui/ui";
import { AgendarRetorno } from "../../agenda/AgendarRetorno";
import { useAcoesDoPedido, type Acao } from "../acoesDaVenda";
import { BlocoAnotacoes, BlocoCliente, BlocoComissao, BlocoDevolucoes, BlocoEnvios, BlocoHistorico, BlocoItens, CartaoDoLink, CONDICAO, DadosDoPedido, ExtrasDoPedido, Parcelas, useAnotacoesDoPedido } from "../BlocosDoPedido";
import { dataBRd, ETAPA, SituacaoSelo, type Etapa } from "../comum";
import { ContaVenda } from "../ContaVenda";
import { JanelasDoPedido } from "../JanelasDoPedido";
import { AprovarNoCelular } from "./AprovarNoCelular";
import "./vendas-celular.css";

const Revisoes = lazy(() => import("../Revisoes"));

/** Uma parte da página que só carrega quando a pessoa abre; fechada, o que foi escrito nela continua. */
function Recolhivel({ titulo, aberta: inicio = false, aoAlternar, children }: { titulo: string; aberta?: boolean; aoAlternar?: (aberta: boolean) => void; children: ReactNode }) {
  const [montada, setMontada] = useState(inicio);
  return (
    <details
      className="cel-cartao vd-recolhivel"
      open={inicio || undefined}
      onToggle={(e) => {
        const aberta = e.currentTarget.open;
        if (aberta) setMontada(true);
        aoAlternar?.(aberta);
      }}
    >
      <summary>
        {titulo}
        <CaretDown aria-hidden="true" />
      </summary>
      {montada && <div className="vd-recolhivel-corpo">{children}</div>}
    </details>
  );
}

export default function PaginaDoCelular({ etapa, id }: { etapa: Etapa; id: string }) {
  const E = ETAPA[etapa];
  const venda = etapa === "venda";
  const can = useCan();
  const nav = useNavigate();
  const p = useQuery({ queryKey: ["pedido", id], queryFn: () => api.call(api.client.GET(`${E.api}/{id}` as "/vendas/{id}", { params: { path: { id } } })) });
  const a = useAcoesDoPedido(etapa, id, p.data);
  const [anotando, setAnotando] = useState(false);
  const anotacoes = useAnotacoesDoPedido(etapa, id, anotando);
  const alcada = useSituacaoDaAlcada("venda", id);
  const [folha, setFolha] = useState<"" | "enviar" | "mais" | "situacao">("");
  const [aprovando, setAprovando] = useState(false);
  const [retorno, setRetorno] = useState(false);
  const fechar = (qual: typeof folha) => () => setFolha((x) => (x === qual ? "" : x));
  // quem veio da lista volta à mesma entrada (rolagem e «voltar» do aparelho); os demais caminhos vão para a lista
  const router = useRouter();
  const daLista = useRouterState({ select: (s) => !!s.location.state.daLista });
  const voltar = () => (daLista ? router.history.back() : void nav({ to: E.rota }));

  const d = p.data;
  const semRede = !d && (p.isPaused || (p.isError && ehErroDeRede(p.error)));
  if (!d || erroDoDetalhe(p))
    return (
      <div className="vd-cel">
        <Tela nome={`pedido:${id}`} topo={<Topo titulo={E.Nome} aoVoltar={voltar} />}>
          {semRede ? (
            <>
              <SemConexao detalhe={`Os dados ${venda ? "da venda" : "do orçamento"} aparecem quando a conexão voltar.`} />
              <Button type="button" className="cel-bt alto" onClick={() => void p.refetch()}>
                Tentar novamente
              </Button>
            </>
          ) : p.isLoading ? (
            <EsqueletoLista />
          ) : erroDoDetalhe(p) ? (
            <ErroCarregar q={p} oque={`${E.artigo} ${E.nome}`} />
          ) : (
            <Empty title="Documento não encontrado" action={<Link to={E.rota} className="btn">Voltar</Link>} />
          )}
        </Tela>
      </div>
    );

  const { numero, convertido, situacoes, motivos } = a;
  const sit = convertido && d.situacao_orcamento ? d.situacao_orcamento : d.situacao;
  const documento = `${E.Nome} nº ${numero}`;
  const ap = alcada.q.data?.aprovacao;
  const decide = ap?.estado === "pendente" && !!ap.pode_decidir;
  if (aprovando && decide && alcada.q.data) return <AprovarNoCelular d={d} documento={documento} situacao={alcada.q.data} ap={ap} aoVoltar={() => setAprovando(false)} aoDecidir={() => setAprovando(false)} />;

  // uma ação preenchida por estado (ver a nota do CEL-06): aprovação > venda do orçamento > nota > editar > enviar
  const porId = (acao: string) => a.doDocumento.find((x) => x.id === acao);
  const enviar: Acao | undefined = a.compartilhar.length ? { id: "enviar", rotulo: "Enviar", icone: PaperPlaneTilt, aoTocar: () => setFolha("enviar") } : undefined;
  const editar = porId("editar");
  const principal: Acao | undefined =
    (decide ? { id: "aprovacao", rotulo: "Analisar aprovação", icone: SealCheck, aoTocar: () => setAprovando(true) } : undefined) ??
    (convertido ? { id: "abrir-venda", rotulo: "Abrir a venda", icone: ShoppingCart, aoTocar: () => void nav({ to: "/vendas/$id", params: { id } }) } : porId(venda ? "emitir-nota" : "gerar-venda")) ??
    editar ??
    enviar;

  const acoesTopo: [AcaoTopo?, AcaoTopo?] = [
    editar && principal?.id !== "editar" ? { rotulo: editar.rotulo, icone: PencilSimple, aoTocar: editar.aoTocar } : undefined,
    { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha("mais") },
  ];
  const doMenu = a.doDocumento.filter((x) => x.id !== principal?.id && x.id !== "editar");
  const retornoAcao: AcaoDaFolha[] = d.cliente_id && can("agenda.editar") ? [{ rotulo: "Agendar retorno", icone: PhoneCall, aoTocar: () => setRetorno(true) }] : [];
  const comoItem = (x: Acao): AcaoDaFolha => ({ rotulo: x.rotulo, icone: x.icone, perigo: x.perigo, aoTocar: x.id === "situacao" ? () => setFolha("situacao") : x.aoTocar });
  // excluir fica por último
  const mais: AcaoDaFolha[] = [...doMenu.filter((x) => !x.perigo).map(comoItem), ...retornoAcao, ...doMenu.filter((x) => x.perigo).map(comoItem)];
  const topoAcoes: [AcaoTopo?, AcaoTopo?] = mais.length ? acoesTopo : [acoesTopo[0]];

  const e = d.endereco_entrega;
  const endereco = e ? [[e.logradouro, e.numero].filter(Boolean).join(", "), e.bairro].filter(Boolean).join(" · ") : "";
  const data = venda ? d.data_venda : d.data_orcamento;
  const subtitulo = [data && rotuloDia(data.slice(0, 10)), d.vendedor_nome].filter(Boolean).join(" · ");

  return (
    <div className="vd-cel">
      <Tela
        nome={`pedido:${id}`}
        testid="pedido-celular"
        topo={<Topo titulo={documento} subtitulo={subtitulo} aoVoltar={voltar} acoes={topoAcoes} />}
        rodape={
          principal ? (
            <RodapeTarefa secundaria={enviar && principal.id !== "enviar" ? { rotulo: enviar.rotulo, icone: enviar.icone, aoTocar: enviar.aoTocar } : undefined} acao={{ rotulo: principal.rotulo, icone: principal.icone, aoTocar: principal.aoTocar, rotuloCarregando: principal.ocupado }} />
          ) : undefined
        }
      >
        <section className="cel-cartao vd-cartao">
          <div className="vd-cartao-topo">
            <h2>{d.cliente_nome || "Consumidor"}</h2>
            <SituacaoSelo s={sit} />
          </div>
          {(endereco || d.prazo_entrega) && <p className="vd-mudo">{[endereco, d.prazo_entrega && `Entrega ${dataBRd(d.prazo_entrega)}`].filter(Boolean).join(" · ")}</p>}
          {(convertido || (venda && d.numero_orcamento) || d.importado) && (
            <div className="vd-selos">
              {convertido && (
                <Link to="/vendas/$id" params={{ id }} className="conv">
                  convertido na venda nº {d.numero_venda}
                </Link>
              )}
              {venda && d.numero_orcamento && <span className="pill-t">do orçamento nº {d.numero_orcamento}</span>}
              {d.importado && <span className="pill-t" data-testid="selo-importado">importado</span>}
            </div>
          )}
        </section>

        {/* ALC-02: alçada de venda; quem decide usa o botão do pé */}
        <AprovacaoCaixa tipo="venda" alvoId={id} lancada={d.situacao.lanca_estoque || d.situacao.lanca_financeiro} semDecidir />
        {d.avisos_cadastro.length > 0 && (
          <div className="aviso-cadastro" role="note" data-testid="avisos-cadastro">
            {d.avisos_cadastro.map((aviso, i) => (
              <p key={i}>
                <b>{aviso.nome}</b>: {aviso.texto}
              </p>
            ))}
          </div>
        )}
        <ErroApoio consultas={venda ? [[situacoes, OQUE.situacoes]] : [[situacoes, OQUE.situacoes], [motivos, OQUE.motivosPerda]]} />

        <Secao titulo={`${d.tipo === "servico" ? "Serviços" : "Produtos"} ${venda ? "da venda" : "do orçamento"}`}>
          <div className="cel-cartao">
            <BlocoItens d={d} noCelular />
          </div>
        </Secao>

        <dl className="cel-cartao vd-totais vd-cartao">
          <div>
            <dt>Itens</dt>
            <dd>{d.itens.length}</dd>
          </div>
          <div>
            <dt>Produtos</dt>
            <dd>{brl(d.total_produtos)}</dd>
          </div>
          {parseNum(d.total_servicos) > 0 && (
            <div>
              <dt>Serviços</dt>
              <dd>{brl(d.total_servicos)}</dd>
            </div>
          )}
          {parseNum(d.frete) > 0 && (
            <div>
              <dt>Frete</dt>
              <dd>{brl(d.frete)}</dd>
            </div>
          )}
          {parseNum(d.desconto_valor) > 0 && (
            <div>
              <dt>Desconto</dt>
              <dd>− {brl(d.desconto_valor)}</dd>
            </div>
          )}
          {parseNum(d.desconto_promocoes) > 0 && (
            <div>
              <dt>Desconto promocional</dt>
              <dd data-testid="ver-desconto-promocional">{brl(d.desconto_promocoes)}</dd>
            </div>
          )}
          {d.cupom_codigo && (
            <div>
              <dt>Cupom {d.cupom_codigo}</dt>
              <dd data-testid="ver-cupom">{brl(d.desconto_cupom)}</dd>
            </div>
          )}
          {d.custo_visivel && (
            <div>
              <dt>Custo</dt>
              <dd>{brl(d.custo_total)}</dd>
            </div>
          )}
          {d.custo_visivel && d.margem_pct && (
            <div data-testid="margem-total">
              <dt>Lucro{d.itens_sem_custo > 0 ? ` (${d.itens_sem_custo} sem custo)` : ""}</dt>
              <dd>
                {brl(d.lucro)} · Margem {n2(d.margem_pct)}%
              </dd>
            </div>
          )}
          <div className="vd-total">
            <dt>Total</dt>
            <dd data-testid="valor-pedido">{brl(d.total)}</dd>
          </div>
        </dl>

        <Secao titulo="Pagamento" resumo={CONDICAO[d.condicao]}>
          {d.parcelas.length > 0 && (
            <div className="cel-cartao vd-parcelas">
              <Parcelas d={d} />
            </div>
          )}
        </Secao>

        <Recolhivel titulo="Cliente">
          <BlocoCliente d={d} />
        </Recolhivel>
        {/* a validade, o motivo da perda e a liberação do gerente se leem sem tocar, como na tela do computador */}
        <Recolhivel titulo="Dados do documento" aberta={!venda || (d.liberacoes ?? []).length > 0}>
          <p className="vd-mudo">
            Criado em {dataHoraBR(d.criado_em)}
            {d.criado_por && ` por ${d.criado_por}`}
          </p>
          <DadosDoPedido etapa={etapa} d={d} sit={sit} convertido={convertido} />
        </Recolhivel>
        <Recolhivel titulo={venda ? "Link de cobrança" : "Link da proposta"}>
          <CartaoDoLink etapa={etapa} id={id} d={d} a={a} />
        </Recolhivel>
        <Recolhivel titulo="Anexos">
          <Anexos entidade="pedido" id={id} podeEditar={can(`${E.perm}.editar`)} variante="cartao" />
        </Recolhivel>
        {venda && can("vendas.devolucoes.ver") && (
          <Recolhivel titulo="Devoluções">
            <BlocoDevolucoes id={id} />
          </Recolhivel>
        )}
        {venda && (
          <Recolhivel titulo="Comissão">
            <BlocoComissao d={d} />
          </Recolhivel>
        )}
        {venda && can("relatorios.custos.ver") && !lerSuporte() && (
          <Recolhivel titulo="Conta da venda">
            <ContaVenda id={id} />
          </Recolhivel>
        )}
        {!venda && (
          <Recolhivel titulo="Revisões">
            <Suspense fallback={<Spinner />}>
              <Revisoes id={id} versao={d.atualizado_em} podeCriar={can("vendas.orcamentos.editar") && !convertido} podeRestaurar={a.podeEditar} aoMudar={a.recarregar} />
            </Suspense>
          </Recolhivel>
        )}
        <Recolhivel titulo="Envios">
          <BlocoEnvios etapa={etapa} id={id} />
        </Recolhivel>
        <Recolhivel titulo="Histórico">
          <BlocoHistorico etapa={etapa} id={id} />
        </Recolhivel>
        <Recolhivel titulo="Anotações" aoAlternar={setAnotando}>
          <BlocoAnotacoes a={anotacoes} />
        </Recolhivel>
        <ExtrasDoPedido etapa={etapa} id={id} d={d} />

        <FolhaDeAcoes aberta={folha === "enviar"} titulo={`Enviar ${E.nome}`} onFechar={fechar("enviar")} acoes={a.compartilhar.map((x) => ({ rotulo: x.rotulo, icone: x.icone, aoTocar: x.aoTocar }))} />
        <FolhaDeAcoes aberta={folha === "mais"} onFechar={fechar("mais")} acoes={mais} />
        <FolhaDeAcoes
          aberta={folha === "situacao"}
          titulo="Alterar situação"
          onFechar={fechar("situacao")}
          acoes={(situacoes.data ?? []).map((s) => ({ rotulo: s.nome, icone: s.id === d.situacao.id ? Check : undefined, aoTocar: () => void (s.id !== d.situacao.id && a.trocar(s.id)) }))}
        />
        {d.cliente_id && retorno && (
          <AgendarRetorno cliente={{ id: d.cliente_id, nome: d.cliente_fantasia || d.cliente_nome }} origemTipo="pedido" origemId={id} titulo={`Retorno sobre ${venda ? "a venda" : "o orçamento"} nº ${numero} · ${d.cliente_fantasia || d.cliente_nome}`} aberto={retorno} onFechar={() => setRetorno(false)} />
        )}
        <JanelasDoPedido etapa={etapa} id={id} d={d} a={a} />
      </Tela>
    </div>
  );
}
