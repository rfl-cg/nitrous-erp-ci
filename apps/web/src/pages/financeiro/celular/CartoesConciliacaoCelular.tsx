// Conciliação de cartões no celular (CEL-14A): adquirente, resumo de recebíveis, parcelas, repasses e arquivos.
// Reaproveita os ganchos e travas de `../cartoes-conciliacao-regras.ts` (mesmo estado em `EstadoDaTela` do computador).
import type { Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, CreditCard, Gear, Link as LinkIcon, UploadSimple, Warning } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { capitalizar } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, dataHoraBR, digits, plural } from "../../../lib/format";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../../ui/ErroCarregar";
import { Microfone } from "../../../ui/Microfone";
import { BotoesPagina } from "../../../ui/Paginacao";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Input, Select, Spinner, Switch, Tabs } from "../../../ui/ui";
import { dataBRd, OQUE, useFinContas, useFinPlano } from "../comum";
import { PendenciasLink } from "../LinkMercadoPago";
import { PendenciasPoint } from "../MaquininhaPoint";
import {
  COMO_CASAMENTO,
  METODO_CARTAO,
  numeroCartao,
  SITUACAO_PARCELA,
  useCartoesAdquirentes,
  useCartoesArquivosQuery,
  useCartoesCandidatosQuery,
  useCartoesConfigQuery,
  useEncerrarPedidoSemDados,
  useCartoesLinhasRepasseQuery,
  useCartoesPaginaEstado,
  useCartoesParcelasQuery,
  useCartoesRepassesQuery,
  useCartoesResumoQuery,
  useConciliarRepasseAcao,
  useConfigCartoes,
  useImportarCartoes,
  useVincularParcelaAcao,
  type Adq,
  type ParcelaAdq,
  type RepasseAdq,
} from "../cartoes-conciliacao-regras";
import "./conciliacao-celular.css";

function ImportarCartoesFolha({ adq, abertura, onClose, onFeito }: { adq: Adq; abertura: number; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const s = useImportarCartoes(adq, abertura, onFeito);
  const arquivoId = useId();
  const motivoId = useId();

  const fecharDeVerdade = () => {
    s.limpar();
    onClose();
  };
  const fechar = useFecharComPergunta(s.sujo, fecharDeVerdade);

  return (
    <>
      <Folha
        aberta
        titulo={`Importar arquivo da ${adq.nome}`}
        onFechar={s.sujo ? fechar.pedir : fecharDeVerdade}
        rodape={
          s.resultado ? (
            <div className="c14-rodape-bts">
              <button type="button" className="btn primary cel-bt" onClick={fecharDeVerdade}>
                Fechar
              </button>
            </div>
          ) : (
            <div className="c14-rodape-folha">
              <div className="c14-rodape-bts">
                <button type="button" className="btn ghost cel-bt" onClick={s.sujo ? fechar.pedir : fecharDeVerdade}>
                  Cancelar
                </button>
                <Button
                  type="button"
                  className="primary cel-bt"
                  carregando={s.enviando}
                  disabled={!s.arquivo}
                  aria-describedby={!s.arquivo ? motivoId : undefined}
                  onClick={() => void s.enviar()}
                  data-testid="cartoes-enviar"
                >
                  Importar
                </Button>
              </div>
              {!s.arquivo && (
                <p id={motivoId} className="c14-motivo" role="note">
                  {s.motivoDesabilitado}
                </p>
              )}
            </div>
          )
        }
      >
        <span ref={fechar.ref} hidden />
        <div className="c14-form">
          {s.resultado ? (
            <div className="c14-grupo" data-testid="cartoes-resultado">
              <p style={{ margin: 0 }}>
                <b>{s.resultado.mensagem}</b>
              </p>
              <dl className="c14-dl">
                <div>
                  <dt>Vendas no arquivo</dt>
                  <dd>{s.resultado.transacoes}</dd>
                </div>
                <div>
                  <dt>Parcelas</dt>
                  <dd>{s.resultado.parcelas}</dd>
                </div>
                <div>
                  <dt>Conciliadas com conta a receber</dt>
                  <dd>{s.resultado.casadas_contas}</dd>
                </div>
                <div>
                  <dt>Ainda sem conta a receber</dt>
                  <dd>{s.resultado.sem_conta}</dd>
                </div>
                <div>
                  <dt>Taxa diferente da esperada</dt>
                  <dd>{s.resultado.divergentes}</dd>
                </div>
                <div>
                  <dt>Repasses com linha no extrato</dt>
                  <dd>{s.resultado.pagamentos_com_linha}</dd>
                </div>
              </dl>
            </div>
          ) : (
            <>
              <p className="c14-nota">
                Arquivo de conciliação da {adq.nome} ({adq.formato}): {adq.origem}. Reimportar o mesmo arquivo não duplica nada.
              </p>
              <div className="c14-grupo">
                <label htmlFor={arquivoId} className="c14-rotulo">
                  Arquivo *
                </label>
                <input id={arquivoId} type="file" accept={adq.aceita || undefined} onChange={(e) => s.setArquivo(e.target.files?.[0] ?? null)} data-testid="cartoes-arquivo" />
                {s.arquivo && (
                  <p className="c14-nota" data-testid="cartoes-arquivo-nome">
                    Arquivo selecionado: <b>{s.arquivo.name}</b>
                  </p>
                )}
              </div>
              {s.erro && (
                <div className="c14-aviso warn" role="alert" data-testid="cartoes-erro">
                  <Warning className="ic" aria-hidden="true" /> {s.erro}
                </div>
              )}
            </>
          )}
        </div>
      </Folha>
      {fechar.node}
    </>
  );
}

function ConfigCartoesFolha({ adq, inicial, abertura, onClose, onFeito }: { adq: Adq; inicial: Schemas["ConfigAdquirente"]; abertura: number; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const contas = useFinContas();
  const plano = useFinPlano();
  const s = useConfigCartoes(adq, inicial, abertura, plano.data, onClose, onFeito);
  const fecharDeVerdade = () => {
    s.limpar();
    onClose();
  };
  const fechar = useFecharComPergunta(s.sujo, fecharDeVerdade);

  return (
    <>
      <Folha
        aberta
        titulo={`Configurar a conciliação da ${adq.nome}`}
        onFechar={s.sujo ? fechar.pedir : fecharDeVerdade}
        rodape={
          <div className="c14-rodape-bts">
            <button type="button" className="btn ghost cel-bt" onClick={s.sujo ? fechar.pedir : fecharDeVerdade}>
              Cancelar
            </button>
            <Button type="button" className="primary cel-bt" carregando={s.salvando} onClick={() => void s.salvar()} data-testid="cartoes-config-salvar">
              Salvar
            </Button>
          </div>
        }
      >
        <span ref={fechar.ref} hidden />
        <div className="c14-form">
          <ErroApoio consultas={[[contas, OQUE.contas], [plano, OQUE.plano]]} />
          <Field label={`${capitalizar(inicial.rotulo_codigo)} desta loja`} error={s.erros.codigo_afiliacao} hint={`Vincula a loja aos arquivos e à conexão da ${adq.nome}. Cada código se aplica a uma loja.`}>
            <Input value={s.f.codigo} onChange={(e) => s.set("codigo", digits(e.target.value))} inputMode="numeric" data-testid="cartoes-cfg-codigo" />
          </Field>
          <Field label={`Conta bancária onde a ${adq.nome} deposita`} error={s.erros.conta_bancaria_id} hint="As linhas do extrato desta conta são conciliadas com os repasses.">
            <Select value={s.f.conta} onChange={(e) => s.set("conta", e.target.value)} placeholder="Nenhuma" options={(contas.data?.items ?? []).filter((x) => x.ativo).map((x) => ({ value: x.id, label: x.nome }))} data-testid="cartoes-cfg-conta" />
          </Field>
          <Field label="Conta do plano para a taxa" error={s.erros.plano_taxa_id} hint="A taxa da adquirente é lançada como despesa nesta conta, na baixa. Vazio = tarifas da DRE.">
            <SelectBusca value={s.f.planoTaxa} onChange={(e) => s.set("planoTaxa", e.target.value)} placeholder="Tarifas (padrão da DRE)" options={s.despesas.map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))} data-testid="cartoes-cfg-plano" />
          </Field>
          <div className="c14-par">
            <Field label="Taxa crédito (%)" error={s.erros.mdr_credito} hint="0 = não conferir.">
              <Input kind="decimal" value={s.f.mdrC} onChange={(e) => s.set("mdrC", e.target.value)} data-testid="cartoes-cfg-mdr-credito" />
            </Field>
            <Field label="Taxa débito (%)" error={s.erros.mdr_debito}>
              <Input kind="decimal" value={s.f.mdrD} onChange={(e) => s.set("mdrD", e.target.value)} data-testid="cartoes-cfg-mdr-debito" />
            </Field>
          </div>
          <div className="c14-par">
            <Field label="Tolerância taxa (%)" error={s.erros.tolerancia_taxa}>
              <Input kind="decimal" value={s.f.tolTaxa} onChange={(e) => s.set("tolTaxa", e.target.value)} />
            </Field>
            <Field label="Tolerância valor (R$)" error={s.erros.tolerancia_valor}>
              <Input kind="moeda" value={s.f.tolValor} onChange={(e) => s.set("tolValor", e.target.value)} />
            </Field>
          </div>
          <Field label="Tolerância de dias" error={s.erros.tolerancia_dias} hint="Entre a data prevista e o vencimento da conta, e entre o repasse e o extrato.">
            <Input kind="inteiro" value={s.f.dias} onChange={(e) => s.set("dias", e.target.value)} />
          </Field>
        </div>
      </Folha>
      {fechar.node}
    </>
  );
}

function VincularParcelaFolha({ parcela, abertura, onClose, onFeito }: { parcela: ParcelaAdq; abertura: number; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const s = useVincularParcelaAcao(parcela, abertura, onClose, onFeito);
  const cand = useCartoesCandidatosQuery(parcela.id, s.q);
  return (
    <Folha
      aberta
      titulo={`Vincular a venda ${parcela.nsu} (${parcela.numero}/${parcela.num_parcelas})`}
      onFechar={onClose}
      rodape={
        <div className="c14-rodape-bts">
          <button type="button" className="btn ghost cel-bt" onClick={onClose}>
            Fechar
          </button>
        </div>
      }
    >
      <div className="c14-form">
        <p className="c14-nota">
          Parcela de {brl(parcela.valor_bruto)} · {parcela.pago_em ? `paga em ${dataBRd(parcela.pago_em)}` : `prevista para ${dataBRd(parcela.previsao)}`}. Contas a receber de cartão em aberto:
        </p>
        <BuscaCelular rotulo="Descrição ou nº da conta" valor={s.q} aoMudar={s.setQ} ditado={<Microfone aoTexto={s.setQ} />} />
        <AvisoAtualizar q={cand} />
        <CorpoDaLista
          q={cand}
          oque="as contas a receber"
          vazio={!cand.data?.length ? <Empty title="Nenhuma conta a receber de cartão em aberto" text="Cadastre a venda no cartão em Contas a receber e volte aqui." /> : null}
        >
          <div className="c14-cand-lista" data-testid="cartoes-candidatos">
            {(cand.data ?? []).map((x) => (
              <div className="c14-cand-card" key={x.lancamento_id}>
                <div className="c14-cand-topo">
                  <div>
                    <b>
                      Conta {x.numero} · {x.descricao}
                    </b>
                    <small>
                      {x.forma} · parcela {x.parcela}/{x.parcelas} · vence {dataBRd(x.vencimento)}
                    </small>
                  </div>
                  <span className="c14-val">{brl(x.saldo)}</span>
                </div>
                <Button type="button" className="cel-bt" carregando={s.ocupado} onClick={() => void s.vincular(x.lancamento_id)} data-testid="cartoes-escolher-conta">
                  Vincular
                </Button>
              </div>
            ))}
          </div>
        </CorpoDaLista>
      </div>
    </Folha>
  );
}

function ConciliarRepasseFolha({ repasse, onClose, onFeito }: { repasse: RepasseAdq; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const s = useConciliarRepasseAcao(repasse, onClose, onFeito);
  const linhas = useCartoesLinhasRepasseQuery(repasse.id);
  return (
    <>
      {s.avisoMaquininha}
      <Folha
        aberta
        titulo={`Conciliar o repasse de ${dataBRd(repasse.data)}`}
        onFechar={onClose}
        rodape={
          <div className="c14-rodape-bts">
            <button type="button" className="btn ghost cel-bt" onClick={onClose}>
              Fechar
            </button>
          </div>
        }
      >
        <div className="c14-form">
          <p className="c14-nota">
            Repasse de {brl(repasse.valor)} ({repasse.parcelas} {plural(repasse.parcelas, "parcela", "parcelas")}, taxa de {brl(repasse.taxa)}). Selecione a linha do extrato que recebeu o depósito.
          </p>
          <CorpoDaLista
            q={linhas}
            oque="as linhas do extrato"
            vazio={!linhas.data?.length ? <Empty title="Nenhuma linha no extrato" text="Importe o extrato do banco em Conciliação bancária." /> : null}
          >
            <div className="c14-cand-lista" data-testid="cartoes-linhas-extrato">
              {(linhas.data ?? []).map((l) => (
                <div className="c14-cand-card" key={l.linha_id}>
                  <div className="c14-cand-topo">
                    <div>
                      <b>{l.descricao}</b>
                      <small>{dataBRd(l.data)}</small>
                    </div>
                    <span className="c14-val in">{brl(l.valor)}</span>
                  </div>
                  <Button
                    type="button"
                    className="primary cel-bt"
                    carregando={s.ocupado && s.linhaEnviando === l.linha_id}
                    disabled={s.ocupado}
                    onClick={() => void s.conciliar(l.linha_id)}
                    data-testid="cartoes-escolher-linha"
                  >
                    Conciliar
                  </Button>
                </div>
              ))}
            </div>
          </CorpoDaLista>
        </div>
      </Folha>
    </>
  );
}

function FiltrosParcelasFolha({
  s,
  abertura,
  onFechar,
}: {
  s: ReturnType<typeof useCartoesPaginaEstado>;
  abertura: number;
  onFechar: () => void;
}) {
  const chave = `cartoes:${s.adq.id}:filtros:ab:${abertura}`;
  const [sit, setSit] = useEstadoDaTela(`${chave}:sit`, s.fSituacao);
  const [conta, setConta] = useEstadoDaTela(`${chave}:conta`, s.fConta);
  const [conc, setConc] = useEstadoDaTela(`${chave}:conc`, s.fConc);
  const [de, setDe] = useEstadoDaTela(`${chave}:de`, s.fDe);
  const [ate, setAte] = useEstadoDaTela(`${chave}:ate`, s.fAte);
  const [div, setDiv] = useEstadoDaTela(`${chave}:div`, s.fDiv);
  const sitId = useId();
  const contaId = useId();
  const concId = useId();

  const aplicar = () => {
    s.setFSituacao(sit);
    s.setFConta(conta);
    s.setFConc(conc);
    s.setFDe(de);
    s.setFAte(ate);
    s.setFDiv(div);
    onFechar();
  };

  const limpar = () => {
    setSit("");
    setConta("");
    setConc("");
    setDe("");
    setAte("");
    setDiv(false);
    s.limparFiltrosParcelas();
    onFechar();
  };

  return (
    <FolhaDeFiltros aberta titulo="Filtrar parcelas" onFechar={onFechar} onLimpar={limpar} onAplicar={aplicar} rotuloAplicar="Aplicar filtros">
      <div className="c14-form">
        <div className="c14-grupo">
          <label htmlFor={sitId} className="c14-rotulo">
            Situação
          </label>
          <Select id={sitId} value={sit} onChange={(e) => setSit(e.target.value)} placeholder="Todas" options={Object.entries(SITUACAO_PARCELA).map(([value, x]) => ({ value, label: x.rotulo }))} data-testid="cartoes-f-situacao" />
        </div>
        <div className="c14-grupo">
          <label htmlFor={contaId} className="c14-rotulo">
            Conta a receber
          </label>
          <Select id={contaId} value={conta} onChange={(e) => setConta(e.target.value)} placeholder="Todas" options={[{ value: "casada", label: "Conciliada" }, { value: "sem_conta", label: "Sem conta" }]} />
        </div>
        <div className="c14-grupo">
          <label htmlFor={concId} className="c14-rotulo">
            Conciliação
          </label>
          <Select id={concId} value={conc} onChange={(e) => setConc(e.target.value)} placeholder="Todas" options={[{ value: "pendente", label: "Sem baixa" }, { value: "conciliada", label: "Baixada pelo repasse" }]} />
        </div>
        <div className="c14-par">
          <Field label="Data de">
            <Input type="date" value={de} onChange={(e) => setDe(e.target.value)} />
          </Field>
          <Field label="até">
            <Input type="date" value={ate} onChange={(e) => setAte(e.target.value)} />
          </Field>
        </div>
        <div className="c14-switch-linha">
          <div className="c14-switch-texto">
            <span className="c14-switch-rotulo">Só taxa divergente</span>
          </div>
          <Switch checked={div} onChange={setDiv} label="Só taxa divergente" />
        </div>
      </div>
    </FolhaDeFiltros>
  );
}

function CartoesPaginaCelular({ adq, opcoes, onTrocar }: { adq: Adq; opcoes: Adq[]; onTrocar: (id: string) => void }) {
  const nav = useNavigate();
  const s = useCartoesPaginaEstado(adq);
  const resumo = useCartoesResumoQuery(adq.id);
  const cfg = useCartoesConfigQuery(adq.id);
  const parcelas = useCartoesParcelasQuery(s.filtroP, s.aba === "parcelas");
  const repasses = useCartoesRepassesQuery(adq.id, s.fRep, s.pageR, s.registrosPorPagina, s.aba === "repasses");
  const arquivos = useCartoesArquivosQuery(adq.id, s.aba === "arquivos");
  const r = resumo.data;
  const c = cfg.data;
  useEncerrarPedidoSemDados(cfg.isError && !c, s.config, () => s.setConfig(false));
  const cartoes = s.montarCartoes(r);
  const [filtrosAberto, setFiltrosAbertoRaw] = useEstadoDaTela(`cartoes:${adq.id}:filtrosAberto`, false);
  const [filtrosAb, setFiltrosAb] = useEstadoDaTela(`cartoes:${adq.id}:filtros:ab`, 0);
  const setFiltrosAberto = (abrir: boolean) => {
    if (abrir && !filtrosAberto) setFiltrosAb((n) => n + 1);
    setFiltrosAbertoRaw(abrir);
  };
  const adqSelectId = useId();
  const semRedeParcelas = (!parcelas.data || parcelas.isPlaceholderData) && (parcelas.isPaused || (parcelas.isError && ehErroDeRede(parcelas.error)));
  const semRedeRepasses = (!repasses.data || repasses.isPlaceholderData) && (repasses.isPaused || (repasses.isError && ehErroDeRede(repasses.error)));
  const semRedeArquivos = !arquivos.data && (arquivos.isPaused || (arquivos.isError && ehErroDeRede(arquivos.error)));

  return (
    <div className="c14-cel">
      <Tela
        nome={`cartoes-conc:${adq.id}`}
        topo={
          <Topo
            titulo="Conciliação de cartões"
            subtitulo={adq.nome}
            aoVoltar={() => void nav({ to: "/financeiro/conciliacao" })}
          />
        }
      >
        <div className="c14-adq-barra">
          <div className="c14-adq-campo">
            <label htmlFor={adqSelectId}>Adquirente</label>
            <Select id={adqSelectId} value={adq.id} onChange={(e) => onTrocar(e.target.value)} options={opcoes.map((a) => ({ value: a.id, label: a.nome }))} aria-label="Adquirente" data-testid="cartoes-adquirente" />
          </div>
          {s.podeAcao && (
            <div className="c14-acoes-topo">
              {!adq.semArquivo && (
                <Button type="button" className="primary cel-bt" onClick={() => s.setImportar(true)} data-testid="cartoes-importar">
                  <UploadSimple className="ic" aria-hidden="true" />
                  Importar arquivo
                </Button>
              )}
              <Button type="button" className="cel-bt" onClick={() => s.setConfig(true)} carregando={s.config && !c && cfg.isFetching} data-testid="cartoes-config" aria-label="Configurar a conciliação de cartões">
                <Gear className="ic" aria-hidden="true" />
                Configurar
              </Button>
              {c?.conectada && (
                <Button type="button" className="cel-bt" onClick={() => void s.sincronizar()} carregando={s.ocupSync} data-testid="cartoes-sincronizar">
                  <ArrowsClockwise className="ic" aria-hidden="true" />
                  Buscar na {adq.nome}
                </Button>
              )}
            </div>
          )}
        </div>

        <p className="c14-nota" data-testid="cartoes-origem">
          {adq.semArquivo
            ? "Vendas da maquininha Point: cobranças aprovadas entram automaticamente e o repasse é conciliado com o extrato."
            : `Arquivo de conciliação da ${adq.nome} (${adq.formato}): concilia parcelas com contas a receber, confere taxas e liga o repasse ao extrato.`}
        </p>

        <PendenciasPoint />
        <PendenciasLink />

        {c && !c.conta_bancaria_id && s.podeAcao && (
          <div className="c14-aviso warn" role="status" data-testid="cartoes-sem-conta">
            <Warning className="ic" aria-hidden="true" /> Selecione a conta bancária onde a {adq.nome} deposita para conciliar os repasses com o extrato.{" "}
            <button type="button" className="c14-link-acao" onClick={() => s.setConfig(true)}>
              Configurar agora
            </button>
          </div>
        )}

        <ErroOpcoes q={resumo} oque="o resumo da conciliação de cartões" />
        <ErroOpcoes q={cfg} oque="a configuração da conciliação de cartões" />

        {resumo.isLoading && <Spinner />}
        {cartoes.length > 0 && (
          <div className="c14-cartoes-grade" data-testid="cartoes-resumo">
            {cartoes.map((x) => (
              <button
                type="button"
                key={x.chave}
                className={`c14-metrica ${x.cor} ${x.on ? "on" : ""}`}
                onClick={x.ao}
                aria-pressed={x.on}
                data-testid={`cartoes-card-${x.chave}`}
              >
                <span>{x.rotulo}</span>
                <b>{x.valor}</b>
                <small>{x.nota}</small>
              </button>
            ))}
          </div>
        )}

        <Tabs
          value={s.aba}
          onChange={s.setAba}
          items={[
            { value: "parcelas", label: "Parcelas" },
            { value: "repasses", label: "Repasses", count: r?.repasses_pendentes_qtd || undefined },
            { value: "arquivos", label: "Arquivos importados" },
          ]}
        />

        {s.aba === "parcelas" && (
          <div className="c14-grupo">
            <BuscaCelular
              rotulo="NSU, autorização ou pedido"
              valor={s.fQ}
              aoMudar={s.setFQ}
              aoFiltrar={() => setFiltrosAberto(true)}
              filtrosAtivos={s.filtrosAtivosParcelas}
              ditado={<Microfone aoTexto={s.setFQ} />}
              testid="cartoes-f-q"
            />
            <AvisoAtualizar q={parcelas} />
            {semRedeParcelas ? (
              <SemConexao detalhe="Reconecte para consultar as parcelas de cartões." />
            ) : estadoDaLista(parcelas, false) === "erro" ? (
              <ErroCarregar q={parcelas} oque="as parcelas" />
            ) : parcelas.isLoading ? (
              <Spinner />
            ) : (parcelas.data?.items ?? []).length === 0 ? (
              <Empty
                icon={<CreditCard className="ic" />}
                title="Nenhuma parcela encontrada"
                text={adq.semArquivo ? "As vendas aparecem quando uma cobrança na maquininha é aprovada." : `Importe o arquivo de conciliação da ${adq.nome} (ou limpe os filtros) para ver as vendas, as taxas e os repasses.`}
                action={
                  s.podeAcao && !adq.semArquivo ? (
                    <button type="button" className="btn primary cel-bt" onClick={() => s.setImportar(true)}>
                      <UploadSimple className="ic" aria-hidden="true" />
                      Importar arquivo
                    </button>
                  ) : undefined
                }
              />
            ) : (
              <>
                <div className="c14-parcela-lista" data-testid="cartoes-parcelas">
                  {(parcelas.data?.items ?? []).map((p) => {
                    const sit = SITUACAO_PARCELA[p.situacao] ?? { rotulo: p.situacao, cor: "sit-azul", tom: "info" as const };
                    return (
                      <article key={p.id} className="cel-cartao c14-parcela" data-testid="cartoes-linha-parcela" data-nsu={p.nsu}>
                        <div className="c14-parcela-topo">
                          <div>
                            <b>
                              {p.nsu} · {p.numero}/{p.num_parcelas}
                            </b>
                            <small>{[p.bandeira, METODO_CARTAO[p.metodo], p.autorizacao && `aut. ${p.autorizacao}`].filter(Boolean).join(" · ")}</small>
                          </div>
                          <span className="c14-selo" style={{ marginTop: 0 }} data-tom={sit.tom}>
                            {sit.rotulo}
                          </span>
                        </div>

                        <div className="c14-parcela-grade">
                          <div className="c14-parcela-col">
                            <span>Bruto</span>
                            <b>{brl(p.valor_bruto)}</b>
                          </div>
                          <div className="c14-parcela-col">
                            <span>Taxa</span>
                            <b>{brl(numeroCartao(p.taxa_mdr) + numeroCartao(p.taxa_antecipacao))}</b>
                            <small>
                              {p.taxa_pct ? `${p.taxa_pct}%` : p.antecipada ? "antecipada" : ""}
                              {p.taxa_esperada_pct && ` (esp. ${p.taxa_esperada_pct}%)`}
                            </small>
                          </div>
                          <div className="c14-parcela-col">
                            <span>Líquido</span>
                            <b>{brl(p.valor_liquido)}</b>
                            <small>
                              {p.pago_em ? dataBRd(p.pago_em) : dataBRd(p.previsao)} · {p.pago_em ? "paga" : "prevista"}
                            </small>
                          </div>
                        </div>

                        {(p.divergente || p.revisao || p.conciliada || p.venda_situacao === "cancelada_parcial") && (
                          <div className="c14-regra-tags">
                            {p.divergente && (
                              <span className="c14-selo" style={{ marginTop: 0 }} data-tom="perigo" data-testid="cartoes-divergente">
                                Taxa diferente
                              </span>
                            )}
                            {p.revisao && (
                              <span className="c14-selo" style={{ marginTop: 0 }} data-tom="aviso" data-testid="cartoes-revisar" title={p.revisao}>
                                Revisar: alterada
                              </span>
                            )}
                            {p.conciliada && (
                              <span className="c14-selo" style={{ marginTop: 0 }} data-tom="sucesso">
                                Baixada pelo repasse
                              </span>
                            )}
                            {p.venda_situacao === "cancelada_parcial" && (
                              <span className="c14-selo" style={{ marginTop: 0 }} data-tom="aviso">
                                Cancelamento parcial
                              </span>
                            )}
                          </div>
                        )}

                        <div className="c14-parcela-pe">
                          {p.lancamento_id ? (
                            <>
                              <div>
                                <Link to="/financeiro/contas-a-receber/$id" params={{ id: p.lancamento_id }} className="c14-link-acao">
                                  Conta {p.lancamento_numero}
                                </Link>
                                {COMO_CASAMENTO[p.casamento] && <small className="c14-nota"> · casada {COMO_CASAMENTO[p.casamento]}</small>}
                              </div>
                              <div className="c14-regra-bts">
                                {s.podeAcao && p.revisao && (
                                  <button type="button" className="c14-link-acao" disabled={s.ocupRevisar} onClick={() => void s.revisarParcela(p)} data-testid="cartoes-revisada">
                                    Marcar como revisada
                                  </button>
                                )}
                                {s.podeAcao && !p.conciliada && (
                                  <button type="button" className="c14-link-acao" disabled={s.ocupSoltar} onClick={() => void s.soltarParcela(p)}>
                                    Desvincular
                                  </button>
                                )}
                              </div>
                            </>
                          ) : p.situacao === "cancelada" ? (
                            <span className="c14-nota">—</span>
                          ) : s.podeAcao ? (
                            <button type="button" className="btn cel-bt" onClick={() => s.setVincular(p)} data-testid="cartoes-vincular">
                              <LinkIcon className="ic" aria-hidden="true" /> Vincular
                            </button>
                          ) : (
                            <span className="c14-nota">Sem conta</span>
                          )}
                        </div>
                      </article>
                    );
                  })}
                </div>
                {(parcelas.data?.total ?? 0) > s.registrosPorPagina && (
                  <div className="c14-pag">
                    <BotoesPagina pagina={s.pageP} total={parcelas.data?.total} tamanho={s.registrosPorPagina} paginar={s.setPageP} botaoClasse="btn ghost" meio={<span>Página {s.pageP}</span>} />
                  </div>
                )}
              </>
            )}
          </div>
        )}

        {s.aba === "repasses" && (
          <div className="c14-grupo">
            <Pilulas
              rotulo="Situação dos repasses"
              valor={s.fRep}
              aoEscolher={s.setFRep}
              opcoes={[
                { valor: "", rotulo: "Todos" },
                { valor: "pendente", rotulo: "Sem extrato" },
                { valor: "conciliado", rotulo: "Conciliados" },
              ]}
            />
            {s.podeAcao && (
              <div className="c14-acoes-topo">
                <Button type="button" className="primary cel-bt" onClick={() => void s.conciliarTodos()} carregando={s.ocupLote} data-testid="cartoes-conciliar-todos">
                  Conciliar todos os prontos
                </Button>
                <Button type="button" className="cel-bt" onClick={() => void s.reprocessar()} carregando={s.ocupReproc} data-testid="cartoes-reprocessar">
                  Conciliar novamente
                </Button>
              </div>
            )}
            <AvisoAtualizar q={repasses} />
            {semRedeRepasses ? (
              <SemConexao detalhe="Reconecte para consultar os repasses de cartões." />
            ) : estadoDaLista(repasses, false) === "erro" ? (
              <ErroCarregar q={repasses} oque="os repasses" />
            ) : repasses.isLoading ? (
              <Spinner />
            ) : (repasses.data?.items ?? []).length === 0 ? (
              <Empty icon={<CreditCard className="ic" />} title="Nenhum repasse registrado" text={`Os repasses constam no arquivo de conciliação do dia do pagamento da ${adq.nome}.`} />
            ) : (
              <>
                <div className="c14-parcela-lista" data-testid="cartoes-repasses">
                  {(repasses.data?.items ?? []).map((x) => {
                    const desabilitado = !x.pronto || x.linhas_candidatas === 0;
                    const motivo = !x.pronto ? x.bloqueio : x.linhas_candidatas === 0 ? "Importe o extrato do banco com este depósito." : "";
                    const motivoId = `rep-motivo-${x.id}`;
                    return (
                      <article key={x.id} className="cel-cartao c14-parcela" data-testid="cartoes-linha-repasse">
                        <div className="c14-parcela-topo">
                          <div>
                            <b>{x.carteira || "Repasse"}</b>
                            <small>
                              {dataBRd(x.data)} · {x.parcelas ? `${x.parcelas} ${plural(x.parcelas, "parcela", "parcelas")} · taxa ${brl(x.taxa)}` : "sem parcelas vinculadas"}
                            </small>
                          </div>
                          <span className="c14-val">{brl(x.valor)}</span>
                        </div>

                        <div className="c14-parcela-pe">
                          {x.conciliado ? (
                            <>
                              <span className="c14-selo" style={{ marginTop: 0 }} data-tom="sucesso">
                                Conciliado
                              </span>
                              {x.extrato_id && (
                                <Link to="/financeiro/conciliacao/$id" params={{ id: x.extrato_id }} className="c14-link-acao">
                                  Ver o extrato
                                </Link>
                              )}
                            </>
                          ) : x.pronto ? (
                            <>
                              <div>
                                <span className="c14-selo" style={{ marginTop: 0 }} data-tom="aviso">
                                  Pronto para conciliar
                                </span>
                                <p className="c14-motivo" style={{ marginTop: 4 }} id={desabilitado ? motivoId : undefined} role={desabilitado ? "note" : undefined}>
                                  {x.linhas_candidatas ? `${x.linhas_candidatas} ${plural(x.linhas_candidatas, "linha", "linhas")} no extrato` : motivo}
                                </p>
                              </div>
                              {s.podeAcao && (
                                <button
                                  type="button"
                                  className="btn primary cel-bt"
                                  disabled={desabilitado}
                                  aria-describedby={desabilitado ? motivoId : undefined}
                                  onClick={() => s.setConciliar(x)}
                                  data-testid="cartoes-conciliar"
                                >
                                  Conciliar
                                </button>
                              )}
                            </>
                          ) : (
                            <>
                              <div>
                                <span className="c14-selo" style={{ marginTop: 0 }} data-tom="perigo">
                                  Com pendência
                                </span>
                                <p className="c14-motivo" style={{ marginTop: 4 }} id={motivoId} role="note" data-testid="cartoes-bloqueio">
                                  {x.bloqueio}
                                </p>
                              </div>
                              {s.podeAcao && (
                                <button type="button" className="btn primary cel-bt" disabled aria-describedby={motivoId} data-testid="cartoes-conciliar">
                                  Conciliar
                                </button>
                              )}
                            </>
                          )}
                        </div>
                      </article>
                    );
                  })}
                </div>
                {(repasses.data?.total ?? 0) > s.registrosPorPagina && (
                  <div className="c14-pag">
                    <BotoesPagina pagina={s.pageR} total={repasses.data?.total} tamanho={s.registrosPorPagina} paginar={s.setPageR} botaoClasse="btn ghost" meio={<span>Página {s.pageR}</span>} />
                  </div>
                )}
              </>
            )}
          </div>
        )}

        {s.aba === "arquivos" && (
          <div className="c14-grupo" data-testid="cartoes-arquivos">
            {semRedeArquivos ? (
              <SemConexao detalhe="Reconecte para consultar os arquivos importados." />
            ) : (
              <ListaCelular
                consulta={arquivos}
                oque="os arquivos"
                rotulo="Arquivos importados"
                itens={arquivos.data ?? []}
                chave={(a) => a.id}
                vazio={<Empty icon={<UploadSimple className="ic" />} title="Nenhum arquivo importado" text={`Importe o arquivo de conciliação da ${adq.nome} para começar.`} />}
                linha={(a) => (
                  <Linha
                    titulo={a.nome}
                    secundaria={`${dataBRd(a.data_referencia)} · ${a.origem === "api" ? `Pela API da ${adq.nome}` : "Arquivo enviado"} · ${a.importado_por} (${dataHoraBR(a.criado_em)})`}
                    valor={`${a.transacoes} ${plural(a.transacoes, "venda", "vendas")}`}
                    situacao={{ texto: `${a.novas} novas · ${a.pagamentos} repasses`, tom: "neutro" }}
                  />
                )}
              />
            )}
          </div>
        )}
      </Tela>

      {filtrosAberto && <FiltrosParcelasFolha s={s} abertura={filtrosAb} onFechar={() => setFiltrosAberto(false)} />}
      {s.importar && <ImportarCartoesFolha adq={adq} abertura={s.importarAb} onClose={() => s.setImportar(false)} onFeito={s.invalidar} />}
      {s.config && c && <ConfigCartoesFolha adq={adq} inicial={c} abertura={s.configAb} onClose={() => s.setConfig(false)} onFeito={s.invalidar} />}
      {s.vincular && <VincularParcelaFolha parcela={s.vincular} abertura={s.vincularAb} onClose={() => s.setVincular(null)} onFeito={s.invalidar} />}
      {s.conciliar && <ConciliarRepasseFolha repasse={s.conciliar} onClose={() => s.setConciliar(null)} onFeito={s.invalidar} />}
    </div>
  );
}

export default function CartoesConciliacaoCelular() {
  const { adq, setAdqId, opcoes } = useCartoesAdquirentes();
  return <CartoesPaginaCelular key={adq.id} adq={adq} opcoes={opcoes} onTrocar={setAdqId} />;
}
