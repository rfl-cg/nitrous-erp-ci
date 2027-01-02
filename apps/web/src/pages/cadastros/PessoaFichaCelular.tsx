// A ficha do cliente, do fornecedor e da transportadora no celular (CEL-04): contato a um toque, situação financeira, o que ele
// compra, os dados do cadastro e, no pé, «Vender». Lê e faz o mesmo que a ficha do computador (`useFichaPessoa`); o Cliente 360
// entra para quem tem permissão de rota. Cada aba de hoje é uma linha de «Registros do cadastro», em tela própria.
import { LinkSimple, NavigationArrow, PencilSimple, Phone, PhoneCall, Repeat, ShoppingCart, Trash, WhatsappLogo } from "@phosphor-icons/react";
import { Link, useNavigate, useRouterState } from "@tanstack/react-router";
import { lazy, Suspense, useState, type ReactNode } from "react";
import { capitalizar, fmtDiaISO, hojeISO } from "../../lib/datas";
import { brl, contagem, dataBR, dataHoraBR, iniciais, maskCPF } from "../../lib/format";
import { OQUE } from "../../lib/nomes-apoio";
import { numeroAte, qtd } from "../../lib/numeros";
import { escopoDe } from "../../lib/offline/armazem";
import { enderecoPrincipal } from "../../lib/pessoa";
import { session, useCan, useMe } from "../../lib/session";
import { useVoltarOu } from "../../lib/voltar";
import { linkWhatsApp } from "../../lib/whatsapp";
import { Anexos } from "../../ui/Anexos";
import { CodigoGerenteModal } from "../../ui/CodigoGerenteModal";
import { Ficha, type Atalho } from "../../ui/celular/Ficha";
import type { AcaoDaFolha } from "../../ui/celular/Folha";
import { Linha } from "../../ui/celular/Linha";
import { Secao } from "../../ui/celular/Secao";
import { Tela } from "../../ui/celular/Tela";
import { Topo } from "../../ui/celular/Topo";
import { ErroOpcoes, NaoEncontrado, detalheNaoEncontrado } from "../../ui/ErroCarregar";
import { LinhaProduto } from "../../ui/LinhaProduto";
import { mascarado, OCULTO, oculto } from "../../ui/Protegido";
import { Spinner } from "../../ui/ui";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { InscreverCadenciaSheet, CadenciasDoCliente, usePodeCadencia } from "../campo/Cadencias";
import { AvisoDoCliente, ExecucaoENotas, quantidadeDe, useAcoesDoPedido, useCliente360, VisitaEOportunidades, type AcoesFicha } from "../campo/Cliente360";
import { ComVender } from "../campo/cliente-vender";
import { comLimiteZero, creditoDoCadastro } from "../campo/credito";
import { dataExtenso } from "../campo/passos";
import { linkNavegarEndereco, telefoneLink } from "../campo/rota-calculo";
import { useRotaCampo, type Cliente360 } from "../campo/rota-local";
import { ErroSaldoAdiantamento } from "../financeiro/AbaterAdiantamento";
import { PAPEIS, type TipoPessoaRota } from "./comum";
import { textoExtra, useCamposExtras } from "./FiltroCampoExtra";
import { LinhaTempoCliente } from "./LinhaTempoCliente";
import { DialogoPortal } from "./PortalClienteEnvio";
import { Privacidade } from "./Privacidade";
import { RedeAviso } from "./RedeCredito";
import { CONTRIBUINTE_NOME, TIPO_PESSOA_NOME, useFichaPessoa, type FichaPessoa } from "./PessoaFichaDados";
import { AvisoMesclado, DetalhesDoCadastro, EventosDoCadastro, SelosDoCadastro, verProtegido, type CadastroDaFicha } from "./PessoaFichaPartes";
import "./cadastro-celular.css";

const DesempenhoFornecedor = lazy(() => import("../estoque/DesempenhoFornecedor").then((m) => ({ default: m.DesempenhoFornecedor })));
const ExtratoPessoa = lazy(() => import("./ExtratoPessoa"));
const Transacoes = lazy(() => import("./Transacoes"));
const FidelidadeExtrato = lazy(() => import("../marketing/FidelidadeExtrato").then((m) => ({ default: m.FidelidadeExtrato })));

type Registro = "transacoes" | "desempenho" | "eventos" | "anexos" | "fidelidade" | "privacidade" | "linha";

export default function PessoaFichaCelular({ rota, id }: { rota: TipoPessoaRota; id: string }) {
  const cfg = PAPEIS[rota];
  const can = useCan();
  const nav = useNavigate();
  const clientes = rota === "clientes";
  const me = useMe().data;
  const f = useFichaPessoa(rota, id);
  const d = f.p.data;
  // o Cliente 360 é o do servidor; sem sinal, o que a rota baixou de manhã
  const ver360 = clientes && can("rotas.visitar|rotas.ver|rotas.editar");
  const rotaCampo = useRotaCampo(ver360 && can("rotas.visitar") && me && !session.suporte ? escopoDe(me) : undefined);
  const resumo = useCliente360(ver360 ? id : null, rotaCampo.data?.clientes_360);
  const c = resumo.data;
  const podeCadencia = usePodeCadencia();
  const [extrato, setExtrato] = useState(false);
  const [dialogo, setDialogo] = useState<"" | "portal" | "retorno" | "cadencia">("");
  const aberto = useRouterState({ select: (s) => (s.location.search as { registro?: Registro }).registro });

  const voltar = useVoltarOu(`/cadastros/${rota}`);
  const abrirRegistro = (registro: Registro) => void nav({ to: ".", search: { registro } as never });

  if (detalheNaoEncontrado(f.p)) return <NaoEncontrado titulo={`${capitalizar(cfg.nome)} não encontrad${cfg.artigo}`} text="Ele pode ter sido excluído." voltar={`/cadastros/${rota}`} />;

  const registros: { id: Registro; titulo: string; resumo?: string }[] = [
    { id: "transacoes", titulo: rota === "transportadoras" ? "Operações" : "Transações" },
    ...(rota === "fornecedores" && can("estoque.compras.ver") ? [{ id: "desempenho" as const, titulo: "Desempenho" }] : []),
    { id: "eventos", titulo: "Eventos" },
    { id: "anexos", titulo: "Anexos", resumo: f.anexos.data?.length ? contagem(f.anexos.data.length, "arquivo", "arquivos") : undefined },
    ...(clientes && can("marketing.fidelidade.ver") ? [{ id: "fidelidade" as const, titulo: "Fidelidade" }] : []),
    ...(can("cadastros.privacidade") ? [{ id: "privacidade" as const, titulo: "Privacidade" }] : []),
    ...(clientes && can("cadastros.clientes.ver") ? [{ id: "linha" as const, titulo: "Linha do tempo" }] : []),
  ];
  const registro = registros.find((r) => r.id === aberto);
  if (registro && d)
    return (
      <div className="cad-cel">
        <Tela nome={`${rota}:${id}:${registro.id}`} topo={<Topo titulo={registro.titulo} subtitulo={d.nome} aoVoltar={voltar} />}>
          <div className="cf-registro">
            <Suspense fallback={<Spinner />}>
              {registro.id === "transacoes" && <Transacoes key={id} rota={rota} id={id} />}
              {registro.id === "desempenho" && <DesempenhoFornecedor id={id} />}
              {registro.id === "eventos" && <EventosDoCadastro rota={rota} id={id} />}
              {registro.id === "anexos" && (
                <>
                  <ErroOpcoes q={f.anexos} oque={OQUE.anexos} />
                  <Anexos entidade={cfg.papel} id={id} podeEditar={can(`${cfg.perm}.editar`)} podeEnviar />
                </>
              )}
              {registro.id === "fidelidade" && <FidelidadeExtrato clienteId={id} />}
              {registro.id === "privacidade" && <Privacidade rota={rota} id={id} codigo={d.codigo} anonimizadoEm={d.anonimizado_em ?? undefined} completaEm={d.anonimizacao_completa_em ?? undefined} />}
              {registro.id === "linha" && <LinhaTempoCliente id={id} />}
            </Suspense>
          </div>
        </Tela>
      </div>
    );

  const end = d ? enderecoPrincipal(d.enderecos) : undefined;
  // contato mascarado ou oculto: sem atalho (o número só aparece por «Mostrar», nos dados cadastrais)
  const fechado = (v?: string | null) => !v || mascarado(v);
  const contatoOculto = oculto(d, "contato");
  const ligar = !contatoOculto ? [d?.celular, d?.telefone].find((t) => !fechado(t)) : undefined;
  const rua = !contatoOculto && end && !fechado(end.logradouro) && !mascarado(end.numero) ? [end.logradouro, end.numero].filter(Boolean).join(", ") : "";
  const subtitulo = end ? [rua || undefined, end.bairro || end.cidade].filter(Boolean).join(" · ") || undefined : undefined;
  const atalhos: Atalho[] = d
    ? [
        ...(ligar
          ? [
              { rotulo: "WhatsApp", icone: WhatsappLogo, href: linkWhatsApp(ligar) },
              { rotulo: "Ligar", icone: Phone, href: telefoneLink(ligar) },
            ]
          : []),
        ...(rua && end?.cidade ? [{ rotulo: "Rota", icone: NavigationArrow, href: linkNavegarEndereco(`${rua}, ${end.bairro ? `${end.bairro}, ` : ""}${end.cidade} - ${end.uf}`) }] : []),
      ]
    : [];

  const outras: AcaoDaFolha[] = d
    ? [
        ...(clientes && (can("cadastros.clientes.editar") || can("financeiro.receber.editar")) ? [{ rotulo: "Enviar portal ao cliente", icone: LinkSimple, aoTocar: () => setDialogo("portal") }] : []),
        ...(clientes && can("agenda.editar") ? [{ rotulo: "Agendar retorno", icone: PhoneCall, aoTocar: () => setDialogo("retorno") }] : []),
        ...(clientes && podeCadencia ? [{ rotulo: "Inscrever em cadência", icone: Repeat, aoTocar: () => setDialogo("cadencia") }] : []),
        ...(can(`${cfg.perm}.excluir`) ? [{ rotulo: "Excluir", icone: Trash, perigo: true, aoTocar: () => void f.excluir() }] : []),
      ]
    : [];

  return (
    <div className="cad-cel">
      <ComVender>
        {(v) => (
          <Ficha
            nome={`${rota}:${id}`}
            titulo={d?.nome ?? capitalizar(cfg.nome)}
            subtitulo={subtitulo}
            aoVoltar={voltar}
            acoes={d && can(`${cfg.perm}.editar`) ? [{ rotulo: "Editar", icone: PencilSimple, aoTocar: () => void nav({ to: `/cadastros/${rota}/${id}/editar` as never }) }] : undefined}
            atalhos={atalhos}
            acao={clientes && v && d ? { rotulo: "Vender", icone: ShoppingCart, carregando: v.ocupado, rotuloCarregando: "Abrindo o pedido…", aoTocar: () => v.vender({ id, nome: d.nome }) } : undefined}
            outrasAcoes={outras}
            consulta={f.p}
            oque={`o cadastro d${cfg.artigo} ${cfg.nome}`}
          >
            {d && (
              <>
                <div className="cf-selos">
                  <SelosDoCadastro rota={rota} d={d} rfm={f.rfm.data} risco={f.risco.data} />
                </div>
                <div className="cf-avisos">
                  <Restricao rota={rota} d={d} liberar={clientes && can(`${cfg.perm}.editar`) ? () => f.setLiberando(true) : undefined} />
                  <AvisoMesclado rota={rota} d={d} />
                  <ErroOpcoes q={resumo} oque="as compras e as visitas do cliente" />
                  {/* com o crédito oculto, o aviso de conta vencida (que traz o total) também não aparece */}
                  {c?.alertas.filter((a) => a.tipo !== "titulos_vencidos" || !oculto(d, "credito")).map((a, n) => <AvisoDoCliente key={`${a.tipo}-${n}`} nivel={a.nivel}>{a.texto}</AvisoDoCliente>)}
                </div>
                <Financeiro rota={rota} d={d} c={c} adiantamento={f.adiantamento} verContas={(clientes ? can("financeiro.receber.ver") && !oculto(d, "credito") : can("financeiro.pagar.ver")) ? () => setExtrato(true) : undefined} />
                {c && <Compras c={c} verTodas={() => abrirRegistro("transacoes")} />}
                {c && (
                  <>
                    <VisitaEOportunidades c={c} />
                    <CadenciasDoCliente clienteId={c.cliente_id} nome={c.nome} />
                    <ExecucaoENotas c={c} />
                  </>
                )}
                <Dados rota={rota} d={d} c={c} fotoUrl={f.fotoUrl} />
                <Secao titulo="Registros do cadastro">
                  <ul className="cel-cartao cf-linhas">
                    {registros.map((r) => <Linha key={r.id} titulo={r.titulo} secundaria={r.resumo} aoTocar={() => abrirRegistro(r.id)} seta testid={`registro-${r.id}`} />)}
                  </ul>
                </Secao>
              </>
            )}
          </Ficha>
        )}
      </ComVender>
      {d && extrato && rota !== "transportadoras" && (
        <Suspense fallback={null}>
          <ExtratoPessoa id={id} nome={d.nome} papel={clientes ? "cliente" : "fornecedor"} aberto onFechar={() => setExtrato(false)} />
        </Suspense>
      )}
      {d && dialogo === "portal" && <DialogoPortal clienteId={id} nome={d.nome} onClose={() => setDialogo("")} />}
      {d && <AgendarRetorno cliente={{ id, nome: d.nome }} origemTipo="pessoa" origemId={id} aberto={dialogo === "retorno"} onFechar={() => setDialogo("")} />}
      {d && clientes && podeCadencia && <InscreverCadenciaSheet aberto={dialogo === "cadencia"} onFechar={() => setDialogo("")} alvo={{ cliente_id: id }} nome={d.nome} />}
      <CodigoGerenteModal
        aberto={f.liberando}
        titulo="Liberar para venda"
        texto="O cliente volta a ser atendido normalmente. A liberação é feita apenas pelo gerente: informe o código de gerente. A alteração fica registrada no histórico."
        acao="Liberar"
        erro={f.erroCodigo}
        aoFechar={f.fecharLiberacao}
        aoConfirmar={f.liberarVenda}
      />
      {f.confirmacao}
    </div>
  );
}

/** Espera ou bloqueio de venda (cliente) e de compra (fornecedor), com o motivo e o «Liberar para venda». */
function Restricao({ rota, d, liberar }: { rota: TipoPessoaRota; d: CadastroDaFicha; liberar?: () => void }) {
  if (rota === "fornecedores" && d.compra_situacao && d.compra_situacao !== "liberado" && d.compra_motivo) return <div className="alert warn">{d.compra_motivo}</div>;
  if (rota !== "clientes" || !d.venda_situacao || d.venda_situacao === "liberado") return null;
  return (
    <div className="alert warn">
      <span data-testid="ficha-venda-motivo">
        {d.venda_motivo}
        {d.venda_libera_em ? ` · liberação em ${fmtDiaISO(d.venda_libera_em)}` : ""}
      </span>
      {liberar && (
        <button type="button" className="btn cel-bt largo" onClick={liberar} data-testid="liberar-venda">
          Liberar para venda
        </button>
      )}
    </div>
  );
}

function LinhaDeValor({ titulo, detalhe, acao, vencido }: { titulo: ReactNode; detalhe?: ReactNode; acao?: { rotulo: string; aoTocar: () => void; testid?: string; desligada?: boolean; nome?: string }; vencido?: boolean }) {
  return (
    <li className="cf-linha">
      <span>
        <b>{titulo}</b>
        {detalhe && <small className={vencido ? "venc" : undefined}>{detalhe}</small>}
      </span>
      {acao && (
        <button type="button" className="cel-link" onClick={acao.aoTocar} disabled={acao.desligada} aria-label={acao.nome} data-testid={acao.testid}>
          {acao.rotulo}
        </button>
      )}
    </li>
  );
}

function Financeiro({ rota, d, c, adiantamento, verContas }: { rota: TipoPessoaRota; d: CadastroDaFicha; c: Cliente360 | undefined; adiantamento: FichaPessoa["adiantamento"]; verContas?: () => void }) {
  const acao = verContas ? { rotulo: "Ver contas", aoTocar: verContas, testid: "extrato-abrir" } : undefined;
  if (rota === "transportadoras") return null;
  if (rota === "fornecedores") {
    const saldo = adiantamento.data && Number(adiantamento.data.saldo) > 0 ? adiantamento.data.saldo : null;
    if (!acao && !saldo && !adiantamento.isError) return null;
    return (
      <Secao titulo="Situação financeira">
        <ErroSaldoAdiantamento q={adiantamento} />
        <ul className="cel-cartao cf-linhas">
          <LinhaDeValor
            titulo={saldo ? <>Adiantamento disponível de <span data-testid="adiantamento-disponivel">{brl(saldo)}</span></> : "Contas do fornecedor"}
            detalhe={saldo ? "Abatido nas próximas contas a pagar" : undefined}
            acao={acao}
          />
        </ul>
      </Secao>
    );
  }
  const credito = oculto(d, "credito");
  const vencidos = (!credito && c?.titulos_vencidos) || [];
  // a conta do servidor (rede e vendas aprovadas incluídas); sem o Cliente 360, a mesma conta com o que o cadastro trouxe
  const uso = comLimiteZero(c?.credito ?? creditoDoCadastro(d), d.limite_zero_vale);
  const disponivel = uso.disponivel ?? null;
  return (
    <Secao titulo="Situação financeira">
      <ul className="cel-cartao cf-linhas">
        <LinhaDeValor
          titulo={credito ? "Saldo devedor" : <>Saldo devedor de <span data-testid="em-aberto">{brl(d.em_aberto)}</span></>}
          detalhe={credito || (c && oculto(c.credito, "credito")) ? OCULTO : c ? (vencidos.length ? `${contagem(vencidos.length, "conta vencida", "contas vencidas")} · ${brl(c.total_vencido)}` : "Nenhuma conta vencida") : undefined}
          vencido={vencidos.length > 0}
          acao={acao}
        />
        <LinhaDeValor
          titulo={credito ? "Crédito disponível" : disponivel === null ? "Sem limite de crédito" : <>Crédito disponível de <span data-testid="credito-disponivel">{brl(disponivel)}</span></>}
          detalhe={credito ? OCULTO : uso.limite ? `Limite de ${brl(uso.limite)} · em uso ${brl(uso.em_uso)}` : undefined}
          vencido={!credito && !!uso.limite && Number(uso.em_uso) > Number(uso.limite)}
        />
        <LinhaDeValor titulo={<>Comprado em 12 meses: <span data-testid="comprado-12">{brl(d.comprado_12_meses)}</span></>} />
      </ul>
      <RedeAviso rede={d.rede} />
      {vencidos.length > 0 && (
        <ul className="cel-cartao cf-linhas" aria-label="Contas vencidas" data-testid="crm-cobrar">
          {vencidos.map((t) => <LinhaDeValor key={`${t.descricao}-${t.vencimento}`} titulo={brl(t.valor)} detalhe={`${t.descricao} · venceu ${dataBR(t.vencimento)}`} />)}
        </ul>
      )}
    </Secao>
  );
}

/** Compras recorrentes e últimas compras; com permissão de pedido, «Adicionar» e «Repetir pedido» agem sobre o pedido do aparelho. */
function Compras(props: { c: Cliente360; verTodas: () => void }) {
  const can = useCan();
  return can("vendas.orcamentos.criar") && !session.suporte ? <ComprasComPedido {...props} /> : <ListasDeCompras {...props} />;
}

function ComprasComPedido(props: { c: Cliente360; verTodas: () => void }) {
  return <ListasDeCompras {...props} acoes={useAcoesDoPedido(props.c)} />;
}

function ListasDeCompras({ c, verTodas, acoes }: { c: Cliente360; verTodas: () => void; acoes?: AcoesFicha }) {
  const ano = hojeISO().slice(0, 4);
  return (
    <>
      {c.nao_levou.length > 0 && (
        <Secao titulo="Compras recorrentes">
          <ul className="cel-cartao cf-linhas" data-testid="crm-nao-levou">
            {c.nao_levou.map((i) => {
              const tem = acoes?.noPedido(i.item_id) ?? 0;
              return (
                <LinhaProduto
                  key={i.item_id}
                  foto={i.foto_id}
                  nome={i.nome}
                  secundaria={`Comprado em ${i.vezes} pedidos`}
                  colunas={[{ titulo: "Média por pedido", valor: `${qtd(i.qtd_media)} ${i.unidade}` }, tem > 0 && { titulo: "No pedido", valor: `${numeroAte(tem, 3)} ${i.unidade}`, tom: "ok" }]}
                  controle={
                    acoes && (
                      <button type="button" className="cel-link" disabled={acoes.ocupado} onClick={() => acoes.por(i)} aria-label={`Adicionar ${numeroAte(quantidadeDe(i), 3)} de ${i.nome}`} data-testid="crm-por">
                        Adicionar {numeroAte(quantidadeDe(i), 3)}
                      </button>
                    )
                  }
                />
              );
            })}
          </ul>
        </Secao>
      )}
      {acoes && acoes.itensNoPedido > 0 && (
        <Link to="/campo/pedido" className="btn cel-bt" data-testid="crm-ver-pedido">
          Ver o pedido ({contagem(acoes.itensNoPedido, "item", "itens")})
        </Link>
      )}
      <Secao titulo="Últimas compras" acao={{ rotulo: "Ver todas", aoTocar: verTodas }}>
        {c.ultimas_compras.length === 0 ? (
          <p className="cf-rodape-cadastro">Nenhuma compra ainda.</p>
        ) : (
          <ul className="cel-cartao cf-linhas" data-testid="crm-compras">
            {c.ultimas_compras.map((p) => (
              <LinhaDeValor
                key={p.pedido_id}
                titulo={p.data.startsWith(ano) ? dataExtenso(p.data) : dataBR(p.data)}
                detalhe={`Pedido ${p.numero} · ${contagem(p.itens, "item", "itens")} · ${brl(p.total)}${acoes && p.linhas_omitidas === "grande" ? " · grande demais para repetir pelo celular" : ""}${acoes && p.linhas_omitidas === "rota" && !p.linhas?.length ? " · os itens não vieram com a rota" : ""}`}
                acao={acoes && p.linhas?.length ? { rotulo: "Repetir pedido", aoTocar: () => acoes.repetir(p), desligada: acoes.ocupado, nome: `Repetir o pedido ${p.numero}`, testid: "crm-repetir" } : undefined}
              />
            ))}
          </ul>
        )}
        {c.dias_sem_compra != null && (
          <p className="cf-rodape-cadastro">
            {c.dias_sem_compra === 0 ? "Última compra hoje" : `Última compra há ${contagem(c.dias_sem_compra, "dia", "dias")}`}
            {c.ciclo_medio_dias ? ` · ciclo de compra: ${contagem(c.ciclo_medio_dias, "dia", "dias")}` : ""}
          </p>
        )}
      </Secao>
    </>
  );
}

function Dados({ rota, d, c, fotoUrl }: { rota: TipoPessoaRota; d: CadastroDaFicha; c: Cliente360 | undefined; fotoUrl: string | null | undefined }) {
  const cfg = PAPEIS[rota];
  const ver = verProtegido(rota, d);
  const extras = useCamposExtras(cfg.papel);
  const linhas: [string, ReactNode][] = [];
  if (d.razao_social && d.razao_social !== d.nome) linhas.push([d.tipo_pessoa === "PF" ? "Nome completo" : "Razão social", d.razao_social]);
  linhas.push(["Documento", d.documento_formatado || oculto(d, "pessoal") ? ver("documento", "pessoal", d.documento_formatado, (v) => (/^\d{11}$/.test(v) ? maskCPF(v) : v)) : "Sem documento"]);
  linhas.push(["Tipo", TIPO_PESSOA_NOME[d.tipo_pessoa]]);
  if (d.tipo_pessoa === "PJ") {
    linhas.push(["Inscrição estadual", d.ie_isento ? "Isento" : d.ie || "—"]);
    if (rota !== "transportadoras") linhas.push(["Contribuinte", CONTRIBUINTE_NOME[d.tipo_contribuinte ?? 0] ?? "—"]);
  }
  const contato = oculto(d, "contato");
  if (d.telefone || contato) linhas.push(["Telefone", ver("telefone", "contato", d.telefone)]);
  if (d.celular) linhas.push(["Celular", ver("celular", "contato", d.celular)]);
  if (d.email || contato) linhas.push(["E-mail", ver("email", "contato", d.email)]);
  if (rota !== "transportadoras") linhas.push(["Vendedor", d.vendedor_nome || "—"]);
  if (c?.responsavel) linhas.push(["Responsável pelas visitas", c.responsavel]);
  if (c?.frequencia) linhas.push(["Frequência de visita", c.frequencia]);
  for (const campo of extras.data ?? []) {
    const v = d.campos_extras?.[campo.id];
    if (v !== undefined && v !== null && v !== "") linhas.push([campo.nome, textoExtra(v)]);
  }
  return (
    <Secao titulo="Dados cadastrais">
      {fotoUrl ? <img className="cf-foto" src={fotoUrl} alt={`Foto de ${d.nome}`} /> : <span className="cl-ini" aria-hidden="true">{iniciais(d.nome)}</span>}
      <ErroOpcoes q={extras} oque="os campos extras" />
      <div className="cel-cartao cf-dados">
        <dl className="cel-dados">
          {linhas.map(([rotulo, valor]) => (
            <div key={rotulo}>
              <dt>{rotulo}</dt>
              <dd>{valor}</dd>
            </div>
          ))}
        </dl>
        <DetalhesDoCadastro rota={rota} d={d} />
      </div>
      <p className="cf-rodape-cadastro">
        {capitalizar(cfg.nome)} #{d.codigo} · criad{cfg.artigo} em {dataBR(d.criado_em)}
        {d.criado_por ? ` por ${d.criado_por}` : ""} · atualizad{cfg.artigo} em {dataHoraBR(d.atualizado_em)}
      </p>
    </Secao>
  );
}
