import { capitalizar, fmtDiaISO } from "../../lib/datas";
import { ArrowLeft, FileText, PencilSimple, Trash } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { RedeAviso } from "./RedeCredito";
import { creditoDoCadastro } from "../campo/credito";
import { brl, dataBR, dataHoraBR, iniciais, maskCPF } from "../../lib/format";
import { enderecoPrincipal, telefoneExibido } from "../../lib/pessoa";
import { OCULTO, oculto } from "../../ui/Protegido";
import { useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { CodigoGerenteModal } from "../../ui/CodigoGerenteModal";
import { Anexos } from "../../ui/Anexos";
import { Spinner, Tabs } from "../../ui/ui";
import { ErroCarregar, ErroOpcoes, NaoEncontrado, erroDoDetalhe } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { AgendarRetorno } from "../agenda/AgendarRetorno";
import { BotaoInscreverCadencia } from "../campo/Cadencias";
import { Privacidade } from "./Privacidade";
import { ErroSaldoAdiantamento } from "../financeiro/AbaterAdiantamento";
import { LinhaTempoCliente } from "./LinhaTempoCliente";
import { PAPEIS, type TipoPessoaRota } from "./comum";
import { EnviarPortalCliente } from "./PortalClienteEnvio";
import { CONTRIBUINTE_NOME, TIPO_PESSOA_NOME, useFichaPessoa } from "./PessoaFichaDados";
import { AvisoMesclado, DetalhesDoCadastro, EventosDoCadastro, SelosDoCadastro, verProtegido } from "./PessoaFichaPartes";

// FOR-02: aba só leitura do fornecedor, em pedaço próprio (não pesa no carregamento da ficha)
const DesempenhoFornecedor = lazy(() => import("../estoque/DesempenhoFornecedor").then((m) => ({ default: m.DesempenhoFornecedor })));
const ExtratoPessoa = lazy(() => import("./ExtratoPessoa"));
const Transacoes = lazy(() => import("./Transacoes"));

const FidelidadeExtrato = lazy(() => import("../marketing/FidelidadeExtrato").then((m) => ({ default: m.FidelidadeExtrato })));
const FichaCelular = lazy(() => import("./PessoaFichaCelular"));

export function PessoaFicha({ rota, id }: { rota: TipoPessoaRota; id: string }) {
  if (useModoUI() === "celular")
    return (
      <Suspense fallback={<Spinner />}>
        <FichaCelular rota={rota} id={id} />
      </Suspense>
    );
  return <FichaDeMesa rota={rota} id={id} />;
}

function FichaDeMesa({ rota, id }: { rota: TipoPessoaRota; id: string }) {
  const cfg = PAPEIS[rota];
  const can = useCan();
  const [extratoAberto, setExtratoAberto] = useState(false);
  const [aba, setAba] = useState<"transacoes" | "desempenho" | "eventos" | "anexos" | "detalhes" | "fidelidade" | "privacidade" | "linha">("transacoes");
  const { p, risco, rfm, adiantamento, anexos, fotoUrl, liberando, setLiberando, erroCodigo, fecharLiberacao, liberarVenda, excluir, confirmacao } = useFichaPessoa(rota, id);

  if (p.isLoading) return <Spinner />;
  if (erroDoDetalhe(p)) return <ErroCarregar q={p} oque={`o cadastro d${cfg.artigo} ${cfg.nome}`} />;
  if (p.error || !p.data) return <NaoEncontrado titulo={`${capitalizar(cfg.nome)} não encontrad${cfg.artigo}`} text="Ele pode ter sido excluído." voltar={`/cadastros/${rota}`} />;
  const d = p.data;
  const end = enderecoPrincipal(d.enderecos);
  // PERM-17: valor mascarado ou oculto, com «Mostrar» para quem pode
  const ver = verProtegido(rota, d);
  // a mesma conta do servidor: o limite que vale (o da rede, se houver) e o que já o ocupa, com as vendas aprovadas sem financeiro
  const credito = creditoDoCadastro(d);
  // limite zero só é limite com a política de venda ativa que o aplica; sem ela, «sem limite», como no celular
  const limite = credito.limite ?? (d.limite_zero_vale ? "0.00" : null);

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={`/cadastros/${rota}`} className="back">
              <ArrowLeft className="ic sm" /> {cfg.titulo}
            </Link>
          </div>
          <h1 style={{ display: "flex", alignItems: "center", gap: 10, flexWrap: "wrap" }}>
            {d.nome}
            <SelosDoCadastro rota={rota} d={d} rfm={rfm.data} risco={risco.data} />
          </h1>
          {rota === "clientes" && d.venda_situacao && d.venda_situacao !== "liberado" && (
            <div className="sub" data-testid="ficha-venda-motivo">
              {d.venda_motivo}
              {d.venda_libera_em ? ` · liberação em ${fmtDiaISO(d.venda_libera_em)}` : ""}
            </div>
          )}
          <div className="sub">
            {capitalizar(cfg.nome)} #{d.codigo} · criad{cfg.artigo} em {dataBR(d.criado_em)}
            {d.criado_por ? ` por ${d.criado_por}` : ""} · atualizad{cfg.artigo} em {dataHoraBR(d.atualizado_em)}
          </div>
        </div>
        <div className="actions">
          {rota === "clientes" && <EnviarPortalCliente clienteId={id} nome={d.nome} />}
          {rota === "clientes" && <AgendarRetorno cliente={{ id, nome: d.nome }} origemTipo="pessoa" origemId={id} />}
          {rota === "clientes" && <BotaoInscreverCadencia clienteId={id} nome={d.nome} />}
          {rota === "clientes" && d.venda_situacao && d.venda_situacao !== "liberado" && can(`${cfg.perm}.editar`) && (
            <button className="btn" onClick={() => setLiberando(true)} data-testid="liberar-venda">
              Liberar para venda
            </button>
          )}
          {(rota === "clientes" ? can("financeiro.receber.ver") && !oculto(d, "credito") : rota === "fornecedores" && can("financeiro.pagar.ver")) && (
            <button className="btn" onClick={() => setExtratoAberto(true)} data-testid="extrato-abrir">
              <FileText className="ic" />
              Extrato
            </button>
          )}
          {can(`${cfg.perm}.excluir`) && (
            <button className="btn ghost" onClick={excluir}>
              <Trash className="ic" />
              Excluir
            </button>
          )}
          {can(`${cfg.perm}.editar`) && (
            <Link to={`/cadastros/${rota}/${id}/editar`} className="btn primary" data-testid="editar">
              <PencilSimple className="ic" />
              Editar
            </Link>
          )}
        </div>
      </div>

      <AvisoMesclado rota={rota} d={d} />

      {extratoAberto && (rota === "clientes" || rota === "fornecedores") && (
        <Suspense fallback={null}>
          <ExtratoPessoa id={id} nome={d.nome} papel={rota === "clientes" ? "cliente" : "fornecedor"} aberto onFechar={() => setExtratoAberto(false)} />
        </Suspense>
      )}
      <div className="ficha">
        <aside className="ficha-card reveal">
          <div className="who">
            {fotoUrl ? <img className="big-avatar" src={fotoUrl} alt="" /> : <div className="big-avatar">{iniciais(d.nome)}</div>}
            <div>
              <b>{d.razao_social || d.nome}</b>
              <span className="mono">{d.documento_formatado || oculto(d, "pessoal") ? ver("documento", "pessoal", d.documento_formatado, (v) => (/^\d{11}$/.test(v) ? maskCPF(v) : v)) : "Sem documento"}</span>
            </div>
          </div>
          {rota === "clientes" && (
            <div className="kpis">
              <div>
                <span>Comprado em 12 meses</span>
                <b className="num" data-testid="comprado-12">{brl(d.comprado_12_meses)}</b>
              </div>
              <div>
                <span>Em aberto</span>
                <b className="num" data-testid="em-aberto">{brl(d.em_aberto)}</b>
              </div>
              <div>
                <span>Limite de crédito</span>
                <b className="num">{oculto(d, "credito") ? OCULTO : limite ? brl(limite) : "Sem limite de crédito"}</b>
                {limite && (
                  <>
                    <div className="bar" data-testid="barra-limite">
                      <i style={{ width: `${Number(limite) > 0 ? Math.min(100, (Number(credito.em_uso) / Number(limite)) * 100) : Number(credito.em_uso) > 0 ? 100 : 0}%`, ...(Number(credito.em_uso) > Number(limite) ? { background: "var(--danger)" } : {}) }} />
                    </div>
                    <small className="muted">
                      Em uso {brl(credito.em_uso)} de {brl(limite)}
                    </small>
                  </>
                )}
                <RedeAviso rede={d.rede} />
              </div>
            </div>
          )}
          {rota === "fornecedores" && <ErroSaldoAdiantamento q={adiantamento} />}
          {rota === "fornecedores" && adiantamento.data && Number(adiantamento.data.saldo) > 0 && (
            <div className="kpis">
              <div>
                <span>Adiantamento disponível</span>
                <b className="num" data-testid="adiantamento-disponivel">{brl(adiantamento.data.saldo)}</b>
                <small className="muted">Abatido nas próximas contas a pagar</small>
              </div>
            </div>
          )}
          <dl className="kv">
            <dt>Tipo</dt>
            <dd>{TIPO_PESSOA_NOME[d.tipo_pessoa]}</dd>
            {d.tipo_pessoa === "PJ" && (
              <>
                <dt>Insc. estadual</dt>
                <dd className="mono">{d.ie_isento ? "Isento" : d.ie || "—"}</dd>
                {rota !== "transportadoras" && (
                  <>
                    <dt>Contribuinte</dt>
                    <dd>{CONTRIBUINTE_NOME[d.tipo_contribuinte ?? 0] ?? "—"}</dd>
                  </>
                )}
              </>
            )}
            <dt>Telefone</dt>
            <dd>{telefoneExibido(d) || oculto(d, "contato") ? ver(d.telefone ? "telefone" : "celular", "contato", telefoneExibido(d)) : "—"}</dd>
            <dt>E-mail</dt>
            <dd className="ell">{d.email || oculto(d, "contato") ? ver("email", "contato", d.email) : "—"}</dd>
            {rota !== "transportadoras" && (
              <>
                <dt>Vendedor</dt>
                <dd>{d.vendedor_nome || "—"}</dd>
              </>
            )}
            <dt>Endereço</dt>
            <dd>
              {end ? (
                <>
                  {oculto(d, "contato") ? <span className="muted">{OCULTO}</span> : end.logradouro}
                  {end.numero ? `, ${end.numero}` : ""}
                  {end.bairro ? ` · ${end.bairro}` : ""}
                  <br />
                  {end.cidade}
                  {end.uf ? ` / ${end.uf}` : ""}
                </>
              ) : (
                "—"
              )}
            </dd>
          </dl>
        </aside>

        <div className="ficha-main reveal">
          <Tabs
            value={aba}
            onChange={setAba}
            items={[
              { value: "transacoes", label: rota === "transportadoras" ? "Operações" : "Transações" },
              ...(rota === "fornecedores" && can("estoque.compras.ver") ? [{ value: "desempenho" as const, label: "Desempenho" }] : []),
              { value: "eventos", label: "Eventos" },
              { value: "anexos", label: "Anexos", count: anexos.data?.length },
              { value: "detalhes", label: "Detalhes" },
              ...(rota === "clientes" && can("marketing.fidelidade.ver") ? [{ value: "fidelidade" as const, label: "Fidelidade" }] : []),
              ...(can("cadastros.privacidade") ? [{ value: "privacidade" as const, label: "Privacidade" }] : []),
              ...(rota === "clientes" && can("cadastros.clientes.ver") ? [{ value: "linha" as const, label: "Linha do tempo" }] : []),
            ]}
          />
          {aba === "transacoes" && (
            <Suspense fallback={<Spinner />}>
              <Transacoes key={id} rota={rota} id={id} />
            </Suspense>
          )}
          {aba === "desempenho" && (
            <Suspense fallback={<Spinner />}>
              <DesempenhoFornecedor id={id} />
            </Suspense>
          )}
          {aba === "linha" && rota === "clientes" && <LinhaTempoCliente id={id} />}
          {aba === "eventos" && <EventosDoCadastro rota={rota} id={id} />}
          {aba === "fidelidade" && (
            <Suspense fallback={<Spinner />}>
              <FidelidadeExtrato clienteId={id} />
            </Suspense>
          )}
          {aba === "anexos" && <ErroOpcoes q={anexos} oque={OQUE.anexos} />}
          {aba === "anexos" && <Anexos entidade={cfg.papel} id={id} podeEditar={can(`${cfg.perm}.editar`)} podeEnviar />}
          {aba === "privacidade" && <Privacidade rota={rota} id={id} codigo={d.codigo} anonimizadoEm={d.anonimizado_em ?? undefined} completaEm={d.anonimizacao_completa_em ?? undefined} />}
          {aba === "detalhes" && <DetalhesDoCadastro rota={rota} d={d} />}
        </div>
      </div>
      <CodigoGerenteModal
        aberto={liberando}
        titulo="Liberar para venda"
        texto="O cliente volta a ser atendido normalmente. A liberação é feita apenas pelo gerente: informe o código de gerente. A alteração fica registrada no histórico."
        acao="Liberar"
        erro={erroCodigo}
        aoFechar={fecharLiberacao}
        aoConfirmar={liberarVenda}
      />
      {confirmacao}
    </>
  );
}
