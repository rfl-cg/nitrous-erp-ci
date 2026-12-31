// Conferência de extrato bancário no celular (CEL-14A, desenho `conciliacao.webp` em `t5.js`).
// Um lançamento por vez: sugestão com motivo, aceitar, selecionar outra conta, criar, dividir, ignorar, desfazer, lote e regras.
import {
  ArrowCounterClockwise,
  Check,
  CheckCircle,
  DotsThreeVertical,
  GitFork,
  ListChecks,
  MagnifyingGlass,
  Plus,
  Prohibit,
  SlidersHorizontal,
  UploadSimple,
} from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { fmtDataHoraCurta } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, plural } from "../../../lib/format";
import { useCentros } from "../../../lib/listas-apoio";
import { parseNum } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { totalPaginas } from "../../../lib/paginacao";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { CodigoGerenteModal } from "../../../ui/CodigoGerenteModal";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, erroDoDetalhe, ErroOpcoes } from "../../../ui/ErroCarregar";
import { Microfone } from "../../../ui/Microfone";
import { BotoesPagina } from "../../../ui/Paginacao";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Input, Motivo, Select, Spinner, useToast } from "../../../ui/ui";
import { dataBRd, OQUE, ROTA, useFinFormas, useFinPlano } from "../comum";
import {
  FILTROS_LINHAS,
  formatarValorExtrato,
  LIMITES_LOTE,
  MOTIVO_SUGESTAO,
  ORIGEM_PROPOSTA,
  PASSA_DO_SALDO,
  POR_PAGINA_CONFERIR,
  REGRA_CONC,
  regraInicialDaLinha,
  resumoMovimento,
  tipoDaLinha,
  useCandidatosDividirQuery,
  useCandidatosLinhaQuery,
  useConciliacaoConferirAcoes,
  useConciliacaoConferirEstado,
  useCriarDaLinha,
  useDividirLinha,
  useExtratoLinhasQuery,
  useExtratoLotesQuery,
  useLoteModal,
  type CandidatoConc,
  type LinhaExtrato,
  type PedidoLote,
  type ResultadoLote,
} from "../conciliacao-regras";
import { ImportarExtratoFolha } from "./ConciliacaoListaCelular";
import { RegraFolha } from "./ConciliacaoRegrasCelular";
import "./conciliacao-celular.css";

function SeloSituacao({ l }: { l: LinhaExtrato }) {
  if (l.situacao === "conciliada") return <span className="c14-selo" style={{ marginTop: 0 }} data-tom="sucesso">Conciliada</span>;
  if (l.situacao === "ignorada") return <span className="c14-selo" style={{ marginTop: 0 }} data-tom="neutro">Ignorada</span>;
  if (l.sugestao) return <span className="c14-selo" style={{ marginTop: 0 }} data-tom="info">Sugestão {l.sugestao.pontos}%</span>;
  if (l.proposta) return <span className="c14-selo" style={{ marginTop: 0 }} data-tom="info">{ORIGEM_PROPOSTA[l.proposta.origem]} {l.proposta.pontos}%</span>;
  return <span className="c14-selo" style={{ marginTop: 0 }} data-tom="aviso">Sem correspondência</span>;
}

function OutroLancamentoFolha({ extrato, l, abertura, onClose, onEscolher }: { extrato: string; l: LinhaExtrato; abertura: number; onClose: () => void; onEscolher: (c: CandidatoConc) => void }) {
  const [q, setQ] = useEstadoDaTela(`outro:${extrato}:${l.id}:ab:${abertura}:q`, "");
  const lista = useCandidatosLinhaQuery(extrato, l.id, q);
  const valor = Math.abs(parseNum(l.valor));
  return (
    <Folha aberta titulo="Selecionar outro lançamento" onFechar={onClose}>
      <div className="c14-form">
        <p className="c14-nota">
          Lançamentos {tipoDaLinha(l) === "receber" ? "a receber" : "a pagar"} em aberto, ou baixados nesta conta e ainda sem linha do banco, do valor mais próximo de {brl(valor)}.
        </p>
        <BuscaCelular rotulo="Descrição, nome ou nº do lançamento" valor={q} aoMudar={setQ} ditado={<Microfone aoTexto={setQ} />} testid="candidato-busca" />
        <AvisoAtualizar q={lista} />
        <CorpoDaLista q={lista} oque="os lançamentos" vazio={(lista.data ?? []).length === 0 ? <p className="c14-nota">Nenhum lançamento encontrado.</p> : null}>
          <div className="c14-cand-lista">
            {(lista.data ?? []).map((c) => {
              const diferente = Math.abs(parseNum(c.valor) - valor) > 0.004;
              const nao = !c.baixa_id && parseNum(c.saldo) < valor;
              const baixaDiferente = !!c.baixa_id && diferente;
              const desabilitado = nao || baixaDiferente;
              const motivoId = `usar-candidato-motivo-${c.lancamento_id}-${c.baixa_id ?? ""}`;
              return (
                <div className="c14-cand-card" key={`${c.lancamento_id}-${c.baixa_id ?? ""}`} data-testid="candidato">
                  <div className="c14-cand-topo">
                    <div>
                      <b>
                        {c.tipo === "pagar" ? "Pagamento" : "Recebimento"} {c.numero} · {c.descricao}
                        {c.parcelas > 1 && ` (${c.parcela}/${c.parcelas})`}
                      </b>
                      <small>
                        {c.entidade_nome && `${c.entidade_nome} · `}
                        {c.baixa_id ? `Baixa de ${dataBRd(c.baixa_data)}` : `Vencimento ${dataBRd(c.vencimento)}`}
                        {c.pontos > 0 && ` · ${c.pontos}%`}
                        {c.regra && ` · regra: ${REGRA_CONC[c.regra] ?? c.regra}`}
                      </small>
                    </div>
                    <span className={`c14-val ${diferente ? "fin-neg" : ""}`}>{brl(c.valor)}</span>
                  </div>
                  <button
                    type="button"
                    className="btn cel-bt"
                    disabled={desabilitado}
                    title={nao ? PASSA_DO_SALDO : baixaDiferente ? "O valor da baixa difere da linha do extrato" : undefined}
                    aria-describedby={desabilitado ? motivoId : undefined}
                    onClick={() => onEscolher(c)}
                    data-testid="usar-candidato"
                  >
                    Conciliar com este
                  </button>
                  {desabilitado && <Motivo id={motivoId}>{nao ? PASSA_DO_SALDO : "O valor da baixa difere da linha do extrato"}</Motivo>}
                </div>
              );
            })}
          </div>
        </CorpoDaLista>
      </div>
    </Folha>
  );
}

function CriarDaLinhaFolha({ extrato, l, abertura, onClose, onDone }: { extrato: string; l: LinhaExtrato; abertura: number; onClose: () => void; onDone: () => void }) {
  const plano = useFinPlano();
  const formas = useFinFormas();
  const centros = useCentros();
  const s = useCriarDaLinha(extrato, l, plano.data, formas.data, abertura, onDone);
  const motivoId = useId();
  const fecharDeVerdade = () => {
    s.limpar();
    onClose();
  };
  const fechar = useFecharComPergunta(s.sujo, fecharDeVerdade);
  const desabilitado = s.salvando || !s.planoId || !s.formaId;

  return (
    <>
      {s.gerenteNode}
      <Folha
        aberta
        titulo={s.tipo === "pagar" ? "Criar pagamento a partir da linha" : "Criar recebimento a partir da linha"}
        onFechar={s.sujo ? fechar.pedir : fecharDeVerdade}
        rodape={
          <div className="c14-rodape-folha">
            <div className="c14-rodape-bts">
              <button type="button" className="btn ghost cel-bt" onClick={s.sujo ? fechar.pedir : fecharDeVerdade}>
                Cancelar
              </button>
              <Button
                type="button"
                className="primary cel-bt"
                carregando={s.salvando}
                disabled={desabilitado}
                aria-describedby={desabilitado && s.motivoDesabilitado ? motivoId : undefined}
                onClick={() => void s.salvar()}
                data-testid="criar-confirmar"
              >
                Criar e baixar
              </Button>
            </div>
            {desabilitado && s.motivoDesabilitado && (
              <p id={motivoId} className="c14-motivo" role="note">
                {s.motivoDesabilitado}
              </p>
            )}
          </div>
        }
      >
        <span ref={fechar.ref} hidden />
        <div className="c14-form">
          <p className="c14-nota">
            {brl(Math.abs(parseNum(l.valor)))} em {dataBRd(l.data)}: o lançamento é criado já baixado, com a data do banco e a conta deste extrato.
          </p>
          {s.erros._ && (
            <div className="c14-aviso warn" role="alert">
              {s.erros._}
            </div>
          )}
          <ErroApoio consultas={[[plano, OQUE.plano], [formas, OQUE.formas], [centros, OQUE.centros]]} />
          <Field label="Descrição" error={s.erros.descricao}>
            <Input value={s.f.descricao} onChange={(e) => s.set("descricao", e.target.value)} maxLength={200} />
          </Field>
          <Field label="Plano de contas" req error={s.erros.plano_conta_id}>
            <SelectBusca value={s.planoId} onChange={(e) => s.set("plano", e.target.value)} placeholder="Selecione" options={s.planos.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="criar-plano" />
          </Field>
          <Field label="Centro de custo" error={s.erros.centro_custo_id}>
            <Select value={s.f.centro} onChange={(e) => s.set("centro", e.target.value)} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
          </Field>
          <Field label="Forma de pagamento" req error={s.erros.forma_pagamento_id}>
            <Select value={s.formaId} onChange={(e) => s.set("forma", e.target.value)} options={s.formasOk.map((x) => ({ value: x.id, label: x.nome }))} data-testid="criar-forma" />
          </Field>
          <Field label="Observação">
            <Input value={s.f.obs} onChange={(e) => s.set("obs", e.target.value)} />
          </Field>
        </div>
      </Folha>
      {fechar.node}
    </>
  );
}

function DividirLinhaFolha({ extrato, l, abertura, onClose, onDone }: { extrato: string; l: LinhaExtrato; abertura: number; onClose: () => void; onDone: () => void }) {
  const [q, setQ] = useEstadoDaTela(`dividir:${extrato}:${l.id}:ab:${abertura}:q`, "");
  const lista = useCandidatosDividirQuery(extrato, l.id, q);
  const cands = lista.data ?? [];
  const s = useDividirLinha(extrato, l, cands, abertura, onDone);
  const val = formatarValorExtrato(l.valor);
  const motivoId = useId();
  const fecharDeVerdade = () => {
    setQ("");
    s.limpar();
    onClose();
  };
  const fechar = useFecharComPergunta(s.sujo, fecharDeVerdade);
  const desabilitado = !s.fecha || s.salvando;

  return (
    <>
      {s.gerenteNode}
      {s.confirmacao}
      <Folha
        aberta
        titulo={s.esc.length >= 2 ? `Conciliar ${s.esc.length} lançamentos com 1 linha` : "Dividir a linha em vários lançamentos"}
        onFechar={s.sujo ? fechar.pedir : fecharDeVerdade}
        rodape={
          <div className="c14-rodape-folha">
            <div className="c14-rodape-bts">
              <button type="button" className="btn ghost cel-bt" onClick={s.sujo ? fechar.pedir : fecharDeVerdade}>
                Cancelar
              </button>
              <Button
                type="button"
                className="primary cel-bt"
                carregando={s.salvando}
                disabled={desabilitado}
                aria-describedby={desabilitado && s.motivoDesabilitado ? motivoId : undefined}
                onClick={() => void s.confirmar()}
                data-testid="dividir-confirmar"
              >
                Conciliar {s.esc.length >= 2 ? `os ${s.esc.length}` : ""}
              </Button>
            </div>
            {desabilitado && s.motivoDesabilitado && (
              <p id={motivoId} className="c14-motivo" role="note">
                {s.motivoDesabilitado}
              </p>
            )}
          </div>
        }
      >
        <span ref={fechar.ref} hidden />
        <div className="c14-form">
          <div className="cel-cartao c14-bloco">
            <p className="c14-desc" style={{ marginTop: 0 }}>
              {l.descricao}
            </p>
            <p className="c14-data">
              {dataBRd(l.data)} · <span className={`c14-val ${val.negativo ? "out" : "in"}`}>{val.texto}</span>
            </p>
          </div>
          <p className="c14-nota">
            Marque os lançamentos {tipoDaLinha(l) === "receber" ? "a receber" : "a pagar"} em aberto liquidados por esta linha. A soma precisa corresponder ao valor do banco.
          </p>
          <BuscaCelular rotulo="Descrição, nome ou nº do lançamento" valor={q} aoMudar={setQ} ditado={<Microfone aoTexto={setQ} />} testid="dividir-busca" />
          <AvisoAtualizar q={lista} />
          <CorpoDaLista q={lista} oque="os lançamentos" vazio={cands.length === 0 ? <p className="c14-nota">Nenhum lançamento em aberto encontrado.</p> : null}>
            <div className="c14-dividir-lista">
              {cands.map((c) => (
                <label className="dividir-item" key={c.lancamento_id} data-testid="dividir-item">
                  <input type="checkbox" checked={s.esc.includes(c.lancamento_id)} onChange={() => s.alternar(c.lancamento_id)} />
                  <span>
                    <b>
                      {c.tipo === "pagar" ? "Pagamento" : "Recebimento"} {c.numero} · {c.descricao}
                      {c.parcelas > 1 && ` (${c.parcela}/${c.parcelas})`}
                    </b>
                    <small>
                      {c.entidade_nome && `${c.entidade_nome} · `}vencimento {dataBRd(c.vencimento)}
                    </small>
                  </span>
                  <span className="num">{brl(c.saldo)}</span>
                </label>
              ))}
            </div>
          </CorpoDaLista>
          <Field label="Tolerância (R$)" hint="Diferença aceita; registrada como desconto ou juros no maior lançamento.">
            <Input inputMode="decimal" value={s.tol} onChange={(e) => s.setTol(e.target.value)} placeholder="0,00" data-testid="dividir-tolerancia" />
          </Field>
          <div className={`c14-aviso ${s.esc.length >= 2 && !s.fecha ? "warn" : "ok"}`} data-testid="dividir-soma">
            Soma dos lançamentos <b>{brl(s.soma)}</b> {s.fecha ? "=" : "≠"} linha do banco <b>{brl(s.alvo)}</b>. Diferença: {brl(Math.abs(s.dif))}
            {s.esc.length >= 2 && !s.fecha && (s.tolN > 0 ? ", acima da tolerância." : ".")}
          </div>
          {s.erro && (
            <div className="c14-aviso warn" role="alert">
              {s.erro}
            </div>
          )}
        </div>
      </Folha>
      {fechar.node}
    </>
  );
}

function LoteFolha({ extrato, pedido, abertura, onClose, onDone }: { extrato: string; pedido: PedidoLote; abertura: number; onClose: () => void; onDone: (r: ResultadoLote) => void }) {
  const s = useLoteModal(extrato, pedido, abertura, onDone);
  const fechar = () => {
    if (s.gravando) return;
    s.descartar();
    onClose();
  };
  return (
    <>
      <Folha
        aberta
        titulo={s.falhas.length > 0 ? "Não foi possível conciliar" : `Aceitar ${s.ok} ${s.ok === 1 ? "linha" : "linhas"}?`}
        onFechar={fechar}
        rodape={
          <div className="c14-rodape-bts">
            <button type="button" className="btn ghost cel-bt" onClick={fechar} disabled={s.gravando} data-testid="lote-cancelar">
              {s.falhas.length > 0 ? "Voltar" : "Cancelar"}
            </button>
            {s.falhas.some((i) => i.pede_codigo_gerente) && (
              <Button type="button" className="primary cel-bt" onClick={() => s.setPedindo({})} disabled={s.rodando} data-testid="lote-liberar">
                Liberar com código do gerente
              </Button>
            )}
            {s.falhas.length > 0 && s.ok > 0 && (
              <Button type="button" className="cel-bt" onClick={() => void s.aceitar(true)} carregando={s.rodando} data-testid="lote-so-validas">
                Conciliar só as {s.ok} sem erro
              </Button>
            )}
            {s.falhas.length === 0 && (
              <Button type="button" className="primary cel-bt" onClick={() => void s.aceitar(false)} carregando={s.rodando} disabled={!s.prev || s.ok === 0} data-testid="lote-confirmar">
                Aceitar {s.ok}
              </Button>
            )}
          </div>
        }
      >
        <div className="c14-form">
          <span ref={s.guarda} hidden />
          {s.erro && (
            <div className="c14-aviso warn" role="alert">
              {s.erro}
            </div>
          )}
          {!s.prev && !s.erro && <Spinner />}
          {s.prev && s.falhas.length === 0 && (
            <div className="c14-grupo" data-testid="lote-resumo">
              <p className="c14-nota">
                {s.ok === 0 ? "Nenhuma linha pendente passa deste critério." : <>Serão conciliadas {s.partes.join(", ")}. Depois, é possível desfazer o lote de uma só vez.</>}
              </p>
              {s.ok > 0 && (
                <p style={{ margin: 0 }}>
                  <b>Total movimentado: {brl(s.prev.total)}</b> ({resumoMovimento(s.prev.criados, s.prev.baixados)}).
                </p>
              )}
              {s.prev.criados > 0 && (
                <p className="c14-nota" data-testid="lote-aviso-criar">
                  Regras de criar lançamento geram lançamentos novos, já baixados. Esta é uma simulação: nada foi salvo ainda.
                </p>
              )}
            </div>
          )}
          {s.prev && s.falhas.length > 0 && (
            <div className="c14-grupo" data-testid="lote-falhas">
              <p className="c14-nota">
                {s.falhas.length} {s.falhas.length === 1 ? "linha não pôde" : "linhas não puderam"} ser conciliada{s.falhas.length === 1 ? "" : "s"}. Por padrão, o lote é integral: nada foi salvo.
              </p>
              {s.falhas.map((i) => (
                <div className="c14-cand-card" key={i.linha_id} data-testid="lote-falha">
                  <div className="c14-cand-topo">
                    <div>
                      <b>{i.descricao || "(sem descrição)"}</b>
                      <small>{i.motivo}</small>
                    </div>
                    <span className="c14-val">{i.valor ? brl(i.valor) : ""}</span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </Folha>
      <CodigoGerenteModal aberto={!!s.pedindo} titulo="Liberação do gerente" texto="Há pagamentos acima do seu teto do dia." acao="Liberar" erro={s.pedindo?.erro} aoFechar={() => s.setPedindo(null)} aoConfirmar={s.liberar} />
    </>
  );
}

export default function ConciliacaoConferirCelular({ id }: { id: string }) {
  const nav = useNavigate();
  const toast = useToast();
  const estado = useConciliacaoConferirEstado(id);
  const dados = useExtratoLinhasQuery(id, estado.query);
  const lotes = useExtratoLotesQuery(id);
  const exDados = dados.data?.extrato;
  const linhas = dados.data?.items ?? [];
  const acoes = useConciliacaoConferirAcoes(id, linhas, estado);
  const s = { ...estado, ...acoes };
  const [maisAcoes, setMaisAcoes] = useEstadoDaTela(`conferir:${id}:maisAcoes`, false);
  const [rejeitar, setRejeitar] = useEstadoDaTela(`conferir:${id}:rejeitar`, false);
  const [resumoFolha, setResumoFolha] = useEstadoDaTela(`conferir:${id}:resumoFolha`, false);
  const limiteId = useId();
  const concluirMotivoId = useId();
  const aceitarLimiteMotivoId = useId();

  const semRede = (!dados.data || dados.isPlaceholderData) && (dados.isPaused || (dados.isError && ehErroDeRede(dados.error)));
  if (dados.isLoading) {
    return (
      <div className="c14-cel">
        <Tela nome={`conciliacao:${id}`} topo={<Topo titulo="Conciliação" aoVoltar={() => void nav({ to: "/financeiro/conciliacao" })} />}>
          <Spinner />
        </Tela>
      </div>
    );
  }
  if (semRede) {
    return (
      <div className="c14-cel">
        <Tela nome={`conciliacao:${id}`} topo={<Topo titulo="Conciliação" aoVoltar={() => void nav({ to: "/financeiro/conciliacao" })} />}>
          <SemConexao detalhe="Reconecte para conferir este extrato bancário." />
        </Tela>
      </div>
    );
  }
  if (erroDoDetalhe(dados)) {
    return (
      <div className="c14-cel">
        <Tela nome={`conciliacao:${id}`} topo={<Topo titulo="Conciliação" aoVoltar={() => void nav({ to: "/financeiro/conciliacao" })} />}>
          <ErroCarregar q={dados} oque="o extrato" />
        </Tela>
      </div>
    );
  }
  if (!exDados) {
    return (
      <div className="c14-cel">
        <Tela nome={`conciliacao:${id}`} topo={<Topo titulo="Conciliação" aoVoltar={() => void nav({ to: "/financeiro/conciliacao" })} />}>
          <Empty
            title="Extrato não encontrado"
            action={
              <Link to="/financeiro/conciliacao" className="btn cel-bt">
                Voltar
              </Link>
            }
          />
        </Tela>
      </div>
    );
  }

  const ex = exDados;
  const atual = s.atual;
  const resolvidas = ex.conciliadas + ex.ignoradas;
  const pct = ex.linhas ? (resolvidas / ex.linhas) * 100 : 0;
  const total = dados.data?.total ?? 0;
  const indiceAtual = atual ? linhas.findIndex((x) => x.id === atual.id) + 1 : 0;
  const posicaoAtual = indiceAtual > 0 ? (s.page - 1) * POR_PAGINA_CONFERIR + indiceAtual : 0;
  const subtitulo = atual ? `${ex.conta_nome} · ${posicaoAtual} de ${total}` : `${ex.conta_nome} · ${resolvidas} de ${ex.linhas}`;
  const valAtual = atual ? formatarValorExtrato(atual.valor) : null;
  const motivoConcluir = ex.pendentes > 0 ? `Resolva todas as ${ex.pendentes} ${plural(ex.pendentes, "linha pendente", "linhas pendentes")} antes de concluir.` : undefined;

  const rodape = (() => {
    if (!s.podeBaixar) return undefined;
    if (!atual) {
      return (
        <RodapeTarefa
          acao={{
            id: "concluir",
            rotulo: "Concluir conciliação",
            icone: Check,
            desabilitado: ex.pendentes > 0,
            motivo: motivoConcluir ? { id: `${concluirMotivoId}-rodape`, texto: motivoConcluir } : undefined,
            testid: "concluir",
            aoTocar: () => void nav({ to: "/financeiro/conciliacao" }),
          }}
        />
      );
    }
    if (atual.situacao !== "pendente") {
      return (
        <RodapeTarefa
          acao={{
            id: `desfazer:${atual.id}`,
            rotulo: "Desfazer",
            icone: ArrowCounterClockwise,
            carregando: s.fazendo === "desfazer",
            desabilitado: s.ocupado && s.fazendo !== "desfazer",
            rotuloCarregando: "Desfazendo…",
            testid: "desfazer",
            aoTocar: () => s.desfazer(atual, true),
          }}
        />
      );
    }
    if (atual.sugestao) {
      const sug = atual.sugestao;
      return (
        <RodapeTarefa
          secundaria={{
            rotulo: "Rejeitar sugestão",
            aoTocar: () => setRejeitar(true),
          }}
          acao={{
            id: `conciliar:${atual.id}`,
            rotulo: "Conciliar",
            icone: Check,
            carregando: s.fazendo === "conciliar",
            desabilitado: s.ocupado && s.fazendo !== "conciliar",
            rotuloCarregando: "Conciliando…",
            testid: "conciliar",
            aoTocar: () => s.conciliar(atual, sug),
          }}
        />
      );
    }
    if (atual.proposta) {
      return (
        <RodapeTarefa
          secundaria={{
            rotulo: "Rejeitar sugestão",
            aoTocar: () => setRejeitar(true),
          }}
          acao={{
            id: `aceitar:${atual.id}`,
            rotulo: "Aceitar proposta",
            icone: Check,
            carregando: s.fazendo === "conciliar",
            desabilitado: s.ocupado && s.fazendo !== "conciliar",
            rotuloCarregando: "Conciliando…",
            testid: "aceitar-proposta",
            aoTocar: () => s.aceitarProposta(atual),
          }}
        />
      );
    }
    return (
      <RodapeTarefa
        secundaria={{
          id: `ignorar:${atual.id}`,
          rotulo: "Ignorar",
          testid: "ignorar",
          protegido: true,
          carregando: s.fazendo === "ignorar",
          desabilitado: s.ocupado && s.fazendo !== "ignorar",
          rotuloCarregando: "Ignorando…",
          aoTocar: () => s.ignorar(atual),
        }}
        acao={{
          id: `criar:${atual.id}`,
          rotulo: "Criar conta",
          icone: Plus,
          aoTocar: () => s.setCriar(true),
        }}
      />
    );
  })();

  return (
    <div className="c14-cel">
      <Tela
        nome={`conciliacao:${id}`}
        topo={
          <Topo
            titulo="Conciliação"
            subtitulo={subtitulo}
            aoTocarSubtitulo={() => setResumoFolha(true)}
            aoVoltar={() => void nav({ to: "/financeiro/conciliacao" })}
            acoes={[
              { rotulo: "Importar extrato", icone: UploadSimple, aoTocar: () => s.setImportar(true), abre: "dialog" },
              { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMaisAcoes(true), abre: "dialog" },
            ]}
          />
        }
        rodape={rodape}
      >
        <AvisoAtualizar q={dados} />
        <div className="cel-cartao c14-prog" data-testid="progresso">
          <div className="c14-prog-topo">
            <strong>
              {resolvidas} de {ex.linhas} linhas resolvidas
            </strong>
            <span className="c14-prog-sub" data-testid="resumo-propostas">
              {ex.pendentes} pendentes
              {ex.pendentes > 0 && ` · ${dados.data?.com_proposta ?? 0} com proposta · ${dados.data?.sem_proposta ?? 0} sem proposta`}
            </span>
          </div>
          <div className="c14-barra" aria-hidden="true">
            <span style={{ width: `${pct}%` }} />
          </div>
          <div className="c14-prog-meta">
            <span>
              {dataBRd(ex.periodo_inicio)} a {dataBRd(ex.periodo_fim)}
            </span>
            {ex.saldo_final !== "" && <span>Saldo do banco: {brl(ex.saldo_final)}</span>}
          </div>
        </div>

        <Pilulas
          rotulo="Filtrar linhas"
          valor={s.filtro}
          aoEscolher={s.setFiltro}
          opcoes={FILTROS_LINHAS.map((f) => ({ valor: f.value, rotulo: f.label }))}
        />

        {atual && valAtual ? (
          <div className="c14-grupo" data-testid="detalhe-linha">
            <Secao titulo="Lançamento no extrato">
              <div className="cel-cartao c14-bloco">
                <p className={`c14-valor-grande ${valAtual.negativo ? "out" : "in"}`}>{valAtual.texto}</p>
                <p className="c14-desc">{atual.descricao || "(sem descrição)"}</p>
                <p className="c14-data">
                  {dataBRd(atual.data)} · {tipoDaLinha(atual) === "receber" ? "entrada" : "saída"}
                  {atual.documento && ` · doc. ${atual.documento}`}
                  {atual.contraparte_doc && ` · CPF/CNPJ ${atual.contraparte_doc}`}
                </p>
              </div>
            </Secao>

            <Secao titulo={atual.situacao === "pendente" ? "Conta correspondente no sistema" : "Situação da linha"}>
              {atual.situacao === "pendente" &&
                (atual.sugestao ? (
                  <div className="cel-cartao c14-bloco" data-testid="candidato">
                    <div className="c14-sug-topo">
                      <div className="c14-sug-info">
                        <strong>{atual.sugestao.entidade_nome || atual.sugestao.descricao}</strong>
                        <small>
                          {atual.sugestao.tipo === "pagar" ? "Pagamento" : "Recebimento"} {atual.sugestao.numero}
                          {atual.sugestao.entidade_nome ? ` · ${atual.sugestao.descricao}` : ""}
                          {atual.sugestao.parcelas > 1 ? ` (${atual.sugestao.parcela}/${atual.sugestao.parcelas})` : ""}
                          {" · "}
                          {atual.sugestao.baixa_id ? `baixa de ${dataBRd(atual.sugestao.baixa_data)}` : `vence em ${dataBRd(atual.sugestao.vencimento)}`}
                        </small>
                      </div>
                      <span className="c14-sug-valor">{brl(atual.sugestao.valor)}</span>
                    </div>
                    <span className="c14-selo" data-tom="sucesso">
                      {MOTIVO_SUGESTAO[atual.sugestao.regra] ?? REGRA_CONC[atual.sugestao.regra] ?? "Sugestão"} ({atual.sugestao.pontos}%)
                    </span>
                  </div>
                ) : atual.proposta ? (
                  <div className="cel-cartao c14-bloco" data-testid="candidato">
                    {atual.proposta.acao === "baixar" && atual.proposta.candidato ? (
                      <>
                        <div className="c14-sug-topo">
                          <div className="c14-sug-info">
                            <strong>{atual.proposta.candidato.entidade_nome || atual.proposta.candidato.descricao}</strong>
                            <small>
                              {atual.proposta.candidato.tipo === "pagar" ? "Pagamento" : "Recebimento"} {atual.proposta.candidato.numero}
                              {" · "}
                              {atual.proposta.candidato.baixa_id ? `baixa de ${dataBRd(atual.proposta.candidato.baixa_data)}` : `vence em ${dataBRd(atual.proposta.candidato.vencimento)}`}
                            </small>
                          </div>
                          <span className="c14-sug-valor">{brl(atual.proposta.candidato.valor)}</span>
                        </div>
                        <span className="c14-selo" data-tom="info" data-testid="proposta-origem">
                          {ORIGEM_PROPOSTA[atual.proposta.origem]}
                          {atual.proposta.regra_nome ? ` “${atual.proposta.regra_nome}”` : ""} ({atual.proposta.pontos}%)
                        </span>
                        {atual.proposta.diferenca && parseNum(atual.proposta.diferenca) !== 0 && (
                          <p className="c14-nota" style={{ marginTop: 4 }}>
                            Diferença de {brl(Math.abs(parseNum(atual.proposta.diferenca)))} dentro da tolerância ({parseNum(atual.proposta.diferenca) > 0 ? "desconto" : "juros"}).
                          </p>
                        )}
                      </>
                    ) : (
                      <>
                        <div className="c14-sug-topo">
                          <div className="c14-sug-info">
                            <strong>Criar lançamento em {atual.proposta.plano_conta_nome}</strong>
                            <small>
                              Regra “{atual.proposta.regra_nome}”{atual.proposta.automatica ? " · automática na importação" : ""}
                            </small>
                          </div>
                        </div>
                        <span className="c14-selo" data-tom="info" data-testid="proposta-origem">
                          {ORIGEM_PROPOSTA[atual.proposta.origem]} ({atual.proposta.pontos}%)
                        </span>
                      </>
                    )}
                  </div>
                ) : (
                  <div className="cel-cartao c14-vazio-sug">
                    <b>Nenhum lançamento em aberto corresponde a esta linha.</b>
                    <small>Selecione outra conta ou crie um lançamento a partir do extrato.</small>
                  </div>
                ))}

              {atual.situacao === "conciliada" && atual.agrupada && (
                <div className="c14-cand-lista">
                  {atual.itens.map((it) => (
                    <div className="c14-cand-card" key={it.baixa_id} data-testid="item-dividido">
                      <div className="c14-cand-topo">
                        <div>
                          <b>
                            {it.tipo === "pagar" ? "Pagamento" : "Recebimento"} {it.numero} · {it.descricao}
                          </b>
                          <small>{it.entidade_nome}</small>
                        </div>
                        <span className="c14-val">{brl(it.valor)}</span>
                      </div>
                    </div>
                  ))}
                  <p className="c14-nota">Esta linha liquidou {atual.itens.length} lançamentos. Desfazer estorna a baixa de cada um.</p>
                </div>
              )}

              {atual.situacao === "conciliada" && atual.lancamento && !atual.agrupada && (
                <div className="cel-cartao c14-bloco">
                  <div className="c14-sug-topo">
                    <div className="c14-sug-info">
                      <strong>
                        {atual.lancamento.tipo === "pagar" ? "Pagamento" : "Recebimento"} {atual.lancamento.numero} · {atual.lancamento.descricao}
                      </strong>
                      <small>
                        {atual.lancamento.entidade_nome && `${atual.lancamento.entidade_nome} · `}
                        {atual.lancamento.baixa_id ? `Baixa de ${dataBRd(atual.lancamento.baixa_data)}` : `Vencimento ${dataBRd(atual.lancamento.vencimento)}`}
                        {atual.regra && ` · regra: ${REGRA_CONC[atual.regra] ?? atual.regra}${atual.regra_nome ? ` “${atual.regra_nome}”` : ""}`}
                      </small>
                    </div>
                    <Link to={`${ROTA[atual.lancamento.tipo]}/$id`} params={{ id: atual.lancamento.lancamento_id }} className="c14-link-acao">
                      Abrir
                    </Link>
                  </div>
                  <p className="c14-nota" style={{ marginTop: 4 }}>
                    {atual.lancamento_criado
                      ? "O lançamento foi criado a partir desta linha."
                      : atual.baixa_criada
                        ? "A baixa foi registrada por esta conciliação."
                        : "Vinculada a uma baixa existente: desfazer não estorna a baixa."}
                  </p>
                </div>
              )}

              {atual.situacao === "ignorada" && (
                <div className="cel-cartao c14-bloco">
                  <p className="c14-nota">Esta linha foi ignorada e não entra na fila de pendentes.</p>
                </div>
              )}
            </Secao>

            {s.podeBaixar && atual.situacao === "pendente" && (
              <ul className="cel-cartao cel-lista" aria-label="Opções para esta linha">
                <Linha
                  inicio={<MagnifyingGlass className="c14-ic" aria-hidden="true" />}
                  titulo="Selecionar outra conta"
                  seta
                  abreDialogo
                  aoTocar={() => s.setOutro(true)}
                  testid="escolher-outro"
                />
                <Linha
                  inicio={<Plus className="c14-ic" aria-hidden="true" />}
                  titulo="Criar conta a partir do extrato"
                  seta
                  abreDialogo
                  aoTocar={() => s.setCriar(true)}
                  testid="criar-lancamento"
                />
                <Linha
                  inicio={<GitFork className="c14-ic" aria-hidden="true" />}
                  titulo="Dividir em vários lançamentos"
                  seta
                  abreDialogo
                  aoTocar={() => s.setDividir(true)}
                  testid="dividir"
                />
                <Linha
                  inicio={<SlidersHorizontal className="c14-ic" aria-hidden="true" />}
                  titulo="Criar regra a partir desta linha"
                  seta
                  abreDialogo
                  aoTocar={() => s.setRegraDe(atual)}
                  testid="criar-regra"
                />
              </ul>
            )}
          </div>
        ) : (
          <Empty
            title={s.filtro === "pendente" && !s.q ? "Nenhuma linha pendente. Tudo foi conferido." : "Nenhum item para conferir aqui"}
            text={s.filtro === "pendente" && !s.q ? "Todas as linhas deste extrato foram resolvidas." : "Selecione outro filtro para ver as demais linhas."}
          />
        )}

        {s.podeBaixar && ex.pendentes > 0 && (
          <div className="cel-cartao c14-lote" data-testid="lote-barra">
            {s.marcadas.length === 0 ? (
              <>
                <div className="c14-lote-linha">
                  <div className="c14-lote-campo">
                    <label htmlFor={limiteId}>Confiança ≥</label>
                    <select id={limiteId} value={s.limite} onChange={(e) => s.setLimite(Number(e.target.value))} data-testid="lote-limite">
                      {LIMITES_LOTE.map((n) => (
                        <option key={n} value={n}>
                          {n} %
                        </option>
                      ))}
                    </select>
                  </div>
                </div>
                <div className="c14-lote-bts">
                  <button
                    type="button"
                    className="btn primary cel-bt"
                    disabled={s.ocupado || (dados.data?.com_proposta ?? 0) === 0}
                    aria-describedby={(dados.data?.com_proposta ?? 0) === 0 ? aceitarLimiteMotivoId : undefined}
                    onClick={() => s.setLote({ limite: s.limite })}
                    data-testid="aceitar-limite"
                  >
                    <ListChecks className="ic" aria-hidden="true" />
                    Aceitar sugestões ≥ {s.limite} %
                  </button>
                  <button
                    type="button"
                    className="btn ghost cel-bt"
                    onClick={() => s.setMarc(linhas.filter((l) => l.situacao === "pendente" && l.proposta).map((l) => l.id))}
                    data-testid="marcar-propostas"
                  >
                    Marcar as com proposta
                  </button>
                </div>
                {(dados.data?.com_proposta ?? 0) === 0 && (
                  <p id={aceitarLimiteMotivoId} className="c14-motivo" role="note">
                    Nenhuma linha pendente tem proposta para aceitar em lote.
                  </p>
                )}
              </>
            ) : (
              <>
                <strong data-testid="lote-selecionadas">
                  {s.marcadas.length} selecionada{s.marcadas.length > 1 ? "s" : ""}
                </strong>
                <div className="c14-lote-bts">
                  <button type="button" className="btn primary cel-bt" disabled={s.ocupado} onClick={() => s.setLote({ linha_ids: s.marcadas })} data-testid="aceitar-selecionadas">
                    <CheckCircle className="ic" aria-hidden="true" />
                    Aceitar selecionadas
                  </button>
                  {s.marcadas.length === 1 && (
                    <>
                      <button
                        type="button"
                        className="btn cel-bt"
                        disabled={s.ocupado}
                        onClick={() => {
                          s.setSel(s.marcadas[0]);
                          s.setDividir(true);
                        }}
                        data-testid="dividir-selecionada"
                      >
                        <GitFork className="ic" aria-hidden="true" />
                        Dividir
                      </button>
                      <button
                        type="button"
                        className="btn cel-bt"
                        disabled={s.ocupado}
                        onClick={() => s.setRegraDe(linhas.find((l) => l.id === s.marcadas[0]) ?? null)}
                        data-testid="regra-da-selecionada"
                      >
                        Criar regra
                      </button>
                    </>
                  )}
                  <button type="button" className="btn ghost cel-bt" onClick={() => s.setMarc([])} data-testid="limpar-selecao">
                    Limpar
                  </button>
                </div>
              </>
            )}
          </div>
        )}

        <Secao titulo="Próximos lançamentos" resumo={String(total)}>
          <div className="c14-grupo">
            <BuscaCelular rotulo="Buscar por texto, documento ou valor" valor={s.q} aoMudar={s.setQ} ditado={<Microfone aoTexto={s.setQ} />} />
            <div className="c14-linhas">
              {linhas.map((l) => {
                const v = formatarValorExtrato(l.valor);
                return (
                  <div key={l.id} className={`linha-wrap ${s.podeBaixar && l.situacao === "pendente" ? "com-sel" : ""}`}>
                    {s.podeBaixar && l.situacao === "pendente" && (
                      <label className="linha-sel" title="Marcar para o lote">
                        <input type="checkbox" checked={s.marc.includes(l.id)} onChange={() => s.alterna(l.id)} aria-label={`Marcar ${l.descricao || "linha"} para o lote`} data-testid="linha-marcar" />
                      </label>
                    )}
                    <button
                      type="button"
                      className={`c14-linha-ext ${l.id === atual?.id ? "cur" : ""} ${l.situacao !== "pendente" ? "done" : ""}`}
                      onClick={() => {
                        s.setSel(l.id);
                        window.scrollTo({ top: 0 });
                      }}
                      data-testid="linha-ext"
                      aria-current={l.id === atual?.id ? "true" : undefined}
                    >
                      <span className="c14-linha-t1">
                        <b>{l.descricao || "(sem descrição)"}</b>
                        <span className={`c14-val ${v.negativo ? "out" : "in"}`}>{v.texto}</span>
                      </span>
                      <span className="c14-linha-t2">
                        <small>
                          {dataBRd(l.data)}
                          {l.contraparte_doc && ` · ${l.contraparte_doc}`}
                        </small>
                        <SeloSituacao l={l} />
                      </span>
                    </button>
                  </div>
                );
              })}
            </div>
            {total > POR_PAGINA_CONFERIR && (
              <div className="c14-pag">
                <BotoesPagina
                  pagina={s.page}
                  total={total}
                  tamanho={POR_PAGINA_CONFERIR}
                  paginar={s.setPage}
                  botaoClasse="btn ghost"
                  meio={
                    <span className="c14-nota">
                      Página {s.page} de {totalPaginas(total, POR_PAGINA_CONFERIR)}
                    </span>
                  }
                />
              </div>
            )}
          </div>
        </Secao>

        <ErroOpcoes q={lotes} oque="os lotes de conciliação" />
        {(lotes.data ?? []).length > 0 && (
          <div data-testid="lotes">
            <Recolhivel titulo={`Lotes de conciliação (${(lotes.data ?? []).length})`} classe="c14-lotes">
              <div className="c14-lotes-lista">
                {(lotes.data ?? []).map((b) => (
                  <div className="c14-lote-item" key={b.id} data-testid="lote-item">
                    <div>
                      <b>{b.origem === "limite" ? `Sugestões ≥ ${b.limite} %` : b.origem === "importacao" ? "Regras automáticas na importação" : "Linhas selecionadas"}</b>
                      <small>
                        {b.linhas} {plural(b.linhas, "linha", "linhas")} · {brl(b.total)} · {resumoMovimento(b.criados, b.baixados, false)} · {b.criado_por} em {fmtDataHoraCurta(b.criado_em)}
                        {b.desfeito_em ? " · desfeito" : b.restantes < b.linhas ? ` · ${b.restantes} ${plural(b.restantes, "ainda conciliada", "ainda conciliadas")}` : ""}
                      </small>
                    </div>
                    {s.podeBaixar && !b.desfeito_em && b.restantes > 0 && (
                      <button type="button" className="btn cel-bt" disabled={s.ocupado} onClick={() => void s.desfazerLote(b, true)} data-testid="desfazer-lote">
                        <ArrowCounterClockwise className="ic" aria-hidden="true" />
                        Desfazer lote
                      </button>
                    )}
                  </div>
                ))}
              </div>
            </Recolhivel>
          </div>
        )}

        <p className="c14-nota">Ao conciliar, a baixa usa a data do banco e a conta deste extrato. Juros e tarifas cobrados pelo banco constam como linhas próprias.</p>
      </Tela>

      <Folha aberta={resumoFolha} titulo="Resumo do extrato" onFechar={() => setResumoFolha(false)}>
        <div className="c14-form">
          <dl className="c14-dl">
            <div>
              <dt>Conta bancária</dt>
              <dd>{ex.conta_nome}</dd>
            </div>
            <div>
              <dt>Período</dt>
              <dd>
                {dataBRd(ex.periodo_inicio)} a {dataBRd(ex.periodo_fim)}
              </dd>
            </div>
            <div>
              <dt>Arquivo</dt>
              <dd>{ex.arquivo_nome}</dd>
            </div>
            <div>
              <dt>Progresso</dt>
              <dd>
                {resolvidas} de {ex.linhas} resolvidas
              </dd>
            </div>
            <div>
              <dt>Conciliadas / ignoradas</dt>
              <dd>
                {ex.conciliadas} / {ex.ignoradas}
              </dd>
            </div>
            <div>
              <dt>Pendentes</dt>
              <dd>{ex.pendentes}</dd>
            </div>
            {ex.saldo_final !== "" && (
              <div>
                <dt>Saldo final do banco</dt>
                <dd>{brl(ex.saldo_final)}</dd>
              </div>
            )}
          </dl>
          <div className="c14-grupo">
            <button
              type="button"
              className="btn primary cel-bt largo"
              disabled={ex.pendentes > 0}
              aria-describedby={ex.pendentes > 0 ? concluirMotivoId : undefined}
              onClick={() => void nav({ to: "/financeiro/conciliacao" })}
              data-testid={atual ? "concluir" : undefined}
            >
              Concluir conciliação
            </button>
            {ex.pendentes > 0 && (
              <p id={concluirMotivoId} className="c14-motivo" role="note">
                Resolva todas as {ex.pendentes} {plural(ex.pendentes, "linha pendente", "linhas pendentes")} antes de concluir.
              </p>
            )}
          </div>
        </div>
      </Folha>

      <FolhaDeAcoes
        aberta={maisAcoes}
        onFechar={() => setMaisAcoes(false)}
        acoes={[
          { rotulo: "Resumo e saldo do extrato", icone: ListChecks, aoTocar: () => setResumoFolha(true) },
          { rotulo: "Regras salvas", icone: SlidersHorizontal, aoTocar: () => void nav({ to: "/financeiro/conciliacao/regras" }) },
          { rotulo: "Importar outro extrato", icone: UploadSimple, aoTocar: () => s.setImportar(true) },
          ...(s.podeBaixar && atual?.situacao === "pendente"
            ? [{ rotulo: "Ignorar esta linha", icone: Prohibit, aoTocar: () => void s.ignorar(atual) }]
            : []),
        ]}
      />

      {atual && (
        <FolhaDeAcoes
          aberta={rejeitar}
          titulo="O que fazer com esta linha?"
          onFechar={() => setRejeitar(false)}
          acoes={[
            { rotulo: "Selecionar outra conta", icone: MagnifyingGlass, aoTocar: () => s.setOutro(true) },
            { rotulo: "Criar conta a partir do extrato", icone: Plus, aoTocar: () => s.setCriar(true) },
            { rotulo: "Dividir em vários lançamentos", icone: GitFork, aoTocar: () => s.setDividir(true) },
            { rotulo: "Ignorar linha", icone: Prohibit, aoTocar: () => void s.ignorar(atual) },
          ]}
        />
      )}

      {s.outro && atual && (
        <OutroLancamentoFolha
          extrato={id}
          l={atual}
          abertura={s.outroAb}
          onClose={() => s.setOutro(false)}
          onEscolher={(c) => {
            s.setOutro(false);
            void s.conciliar(atual, c);
          }}
        />
      )}
      {s.criar && atual && (
        <CriarDaLinhaFolha
          extrato={id}
          l={atual}
          abertura={s.criarAb}
          onClose={() => s.setCriar(false)}
          onDone={() => {
            s.setCriar(false);
            toast("Lançamento criado e baixado com a data do banco");
            s.refresh();
          }}
        />
      )}
      {s.lote && (
        <LoteFolha
          extrato={id}
          pedido={s.lote}
          abertura={s.loteAb}
          onClose={() => s.setLote(null)}
          onDone={(r) => {
            s.setLote(null);
            s.setMarc([]);
            toast(`${r.conciliadas} ${plural(r.conciliadas, "linha conciliada", "linhas conciliadas")}: ${resumoMovimento(r.criados, r.baixados)}${r.falhas > 0 ? `; ${r.falhas} não incluídas` : ""}`);
            s.refresh();
          }}
        />
      )}
      {s.dividir && atual && (
        <DividirLinhaFolha
          extrato={id}
          l={atual}
          abertura={s.dividirAb}
          onClose={() => s.setDividir(false)}
          onDone={() => {
            s.setDividir(false);
            s.setMarc([]);
            toast("Linha conciliada com os lançamentos selecionados");
            s.refresh();
          }}
        />
      )}
      {s.regraDe && (
        <RegraFolha
          inicial={regraInicialDaLinha(s.regraDe)}
          origemId={s.regraDe.id}
          abertura={s.regraDeAb}
          nota={`Criada a partir da linha ${s.regraDe.descricao} do extrato.`}
          onClose={() => s.setRegraDe(null)}
          onSaved={() => {
            s.setRegraDe(null);
            toast("Regra salva: já se aplica às próximas propostas");
            s.refresh();
          }}
        />
      )}
      {s.importar && <ImportarExtratoFolha onClose={() => s.setImportar(false)} abertura={s.importarAb} escopo={`conferir:${id}`} />}
      {s.node}
      {s.gerenteNode}
    </div>
  );
}
