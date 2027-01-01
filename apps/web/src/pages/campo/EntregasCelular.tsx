// CEL-07: visão de celular das entregas (`/campo/entregas` e `/campo/entregas/$id`), seguindo o desenho `entregas.webp`
// e os moldes de `ui/celular/` (CEL-02). Reaproveita os mesmos hooks (`entregas-hooks.ts`), fila offline (`lib/offline/entregas.ts`)
// e prova (`ui/ProvaEntrega.tsx`). Carrega em chunk separado: computador e tablet não baixam este arquivo.
import { ArrowLeft, ArrowRight, Barcode, Camera, Check, CheckCircle, ClipboardText, ClockCountdown, MapPin, MapTrifold, Minus, NavigationArrow, Phone, Plus, Truck, Warning, WarningCircle, X } from "@phosphor-icons/react";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { imprimirDocumento } from "../../lib/documentos";
import { avisoPopupBloqueado, brl, contagem, plural } from "../../lib/format";
import { linkWeb } from "../../lib/links";
import { ativosOuAtual, useFuncionarios } from "../../lib/listas-apoio";
import { arred, numeroAte, qtd as qtdTexto } from "../../lib/numeros";
import { escopoDe, type Escopo } from "../../lib/offline/armazem";
import { cargaAberta, paradaAberta, proximoSeparado, registrar, resumoSeparacao, type Acao, type Carga, type Parada } from "../../lib/offline/entregas";
import { MOTIVOS_NAO_ENTREGUE } from "../../lib/offline/entregas-regras";
import { filaCampo } from "../../lib/offline/fila";
import { useRede } from "../../lib/offline/rede";
import { useCan, useMe } from "../../lib/session";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { comUnidade, juntar, LinhaProduto } from "../../ui/LinhaProduto";
import { CamposProva, ConfirmarProva, useProvaEntrega } from "../../ui/ProvaEntrega";
import { radiosTeclado, useAbasTeclado } from "../../ui/useAbasTeclado";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { Button, Empty, Motivo, Spinner, useToast } from "../../ui/ui";
import { EsqueletoLista } from "../../ui/celular/Estados";
import { Folha } from "../../ui/celular/Folha";
import { Linha, type Tom } from "../../ui/celular/Linha";
import { Pilulas } from "../../ui/celular/Pilulas";
import { Secao } from "../../ui/celular/Secao";
import { chegadaTexto, duracao, ErroMapaEntregas, useMapaEntregas } from "../vendas/rotaEntrega";
import { acharLinha, lerPonto, nomeLinha } from "./entregas-apoio";
import { horaEntrega, nItensEntrega, SEM_SINAL, STATUS_CARGA, STATUS_PARADA, useCargas, useElegiveisCampoQuery, useFalhaEntrega, useNovaCargaCampo, useRevisaoEntregas, useSepararCarga } from "./entregas-hooks";
import { LeitorCodigo } from "./LeitorCodigo";
import "../../ui/celular/ficha.css";
import "../entregas-venda.css";
import "./entregas.css";
import "./entregas-celular.css";

const RotaCargaMapa = lazy(() => import("../vendas/RotaCargaMapa"));

const TOM_CARGA: Record<string, Tom> = { separando: "aviso", pronta: "info", em_rota: "sucesso", concluida: "sucesso", cancelada: "perigo" };

function RevisaoCelular({ e }: { e: Escopo }) {
  const itens = useRevisaoEntregas(e);
  if (!itens.length) return null;
  return (
    <section className="cel-ent-acoes-col" aria-label="Envios que o sistema recusou" data-testid="entregas-revisao">
      {itens.map((i) => (
        <div key={i.id} className="cel-ent-alerta" role="alert">
          <Warning className="ic" aria-hidden="true" />
          <span>{i.erro ?? "O sistema recusou este envio."}</span>
          <div className="cel-ent-alerta-ac">
            <button type="button" className="btn sm" onClick={() => void filaCampo(e).reenviar(i.id)}>Tentar novamente</button>
            <button type="button" className="btn sm" onClick={() => void filaCampo(e).descartar(i.id)}>Descartar</button>
          </div>
        </div>
      ))}
    </section>
  );
}

export default function EntregasCelular() {
  const { id } = useParams({ strict: false }) as { id?: string };
  return id ? <CampoCargaCelular id={id} /> : <ListaCargasCelular />;
}

function ListaCargasCelular() {
  const { data: me } = useMe();
  const can = useCan();
  const e = me ? escopoDe(me) : undefined;
  const cargas = useCargas(e);
  const rede = useRede();
  const [nova, setNova] = useState(false);
  const nav = useNavigate();

  if (!e || !cargas) return <div className="cel cel-ent"><EsqueletoLista /></div>;
  const abertas = cargas.filter(cargaAberta);

  return (
    <div className="cel cel-ent" data-testid="campo-entregas">
      <RevisaoCelular e={e} />
      {can("vendas.entregas.criar") && (
        <div className="cel-ent-acoes-col">
          <Button type="button" className="cel-bt primary largo" onClick={() => setNova(true)} disabled={!rede.online} title={rede.online ? undefined : SEM_SINAL} aria-describedby={rede.online ? undefined : "entregas-nova-motivo"} data-testid="entregas-nova">
            <Plus className="ic" aria-hidden="true" />Nova carga
          </Button>
          {!rede.online && <Motivo id="entregas-nova-motivo">{SEM_SINAL}</Motivo>}
        </div>
      )}
      {abertas.length === 0 ? (
        <Empty icon={<Truck />} title="Nenhuma carga para entregar" text={can("vendas.entregas.criar") ? "Monte uma carga com as vendas faturadas." : "A carga montada pelo escritório aparece aqui e permanece no aparelho, mesmo sem conexão."} />
      ) : (
        <Secao titulo="Cargas abertas" resumo={contagem(abertas.length, "carga", "cargas")}>
          <ul className="cel-cartao">
            {abertas.map((c) => {
              const s = resumoSeparacao(c);
              const sep = c.status === "separando" || c.status === "pronta" ? ` · Separação ${s.completas}/${s.linhas}` : "";
              return (
                <Linha
                  key={c.id}
                  titulo={`Carga nº ${c.numero}`}
                  secundaria={`${contagem(c.paradas.length, "parada", "paradas")} · ${contagem(c.entregues, "entregue", "entregues")}${sep}`}
                  valor={Number(c.a_receber) > 0 ? brl(c.a_receber) : undefined}
                  situacao={{ texto: STATUS_CARGA[c.status] ?? c.status, tom: TOM_CARGA[c.status] ?? "neutro" }}
                  href={`/campo/entregas/${c.id}`}
                  aoTocar={() => void nav({ to: "/campo/entregas/$id", params: { id: c.id } })}
                  seta
                  testid="entrega-carga"
                />
              );
            })}
          </ul>
        </Secao>
      )}
      {nova && (
        <NovaCargaCelular
          e={e}
          onFechar={() => setNova(false)}
          onCriada={(c) => {
            setNova(false);
            void nav({ to: "/campo/entregas/$id", params: { id: c.id } });
          }}
        />
      )}
    </div>
  );
}

function NovaCargaCelular({ e, onFechar, onCriada }: { e: Escopo; onFechar: () => void; onCriada: (c: Carga) => void }) {
  const can = useCan();
  const lista = useElegiveisCampoQuery();
  const funcs = useFuncionarios({ enabled: can("cadastros.funcionarios.ver") });
  const itens = lista.data?.items ?? [];
  const n = useNovaCargaCampo(e, itens, onCriada);
  const entregadores = ativosOuAtual(funcs.data?.items, n.entregador);
  return (
    <Folha
      aberta
      onFechar={onFechar}
      titulo="Nova carga"
      rodape={
        <div className="cel-ent-folha-rodape">
          <Button type="button" className="cel-bt" onClick={onFechar}>Cancelar</Button>
          <Button type="button" className="cel-bt primary" carregando={n.salvando} disabled={!n.marcadas.length || n.salvando || !n.entregador} onClick={() => void n.criar()} data-testid="entregas-separar">
            Separar a carga<ArrowRight className="ic" aria-hidden="true" />
          </Button>
        </div>
      }
    >
      <div className="ent-escolher">
        <p className="ent-sub">Vendas faturadas da loja ainda não entregues.</p>
        {can("cadastros.funcionarios.ver") && (
          <label className="f">
            <span>Entregador</span>
            <select value={n.entregador} onChange={(ev) => n.setEntregador(ev.target.value)} data-testid="entregas-entregador">
              <option value="">Selecione…</option>
              {entregadores.map((f) => <option key={f.id} value={f.id}>{f.nome}</option>)}
            </select>
            <ErroOpcoes q={funcs} oque="os entregadores" />
          </label>
        )}
        <CorpoDaLista
          q={lista}
          oque="as vendas para entregar"
          vazio={itens.length === 0 ? <Empty title="Nenhuma venda para entregar" text="As vendas faturadas que ainda não foram entregues aparecem aqui." /> : null}
        >
          <ul className="cel-cartao">
            {itens.map((v) => {
              const on = !!n.escolhidas[v.pedido_id];
              const sug = Number(v.a_receber_sugerido) > 0;
              return (
                <li key={v.pedido_id} className="cel-ent-venda-item">
                  <label className="cel-ent-venda-check">
                    <input type="checkbox" checked={on} onChange={(ev) => n.setEscolhidas({ ...n.escolhidas, [v.pedido_id]: ev.target.checked })} data-testid="entregas-venda" />
                    <span className="cel-ent-venda-tx">
                      <b>nº {v.numero_venda} · {v.cliente_nome}</b>
                      <small>{v.bairro ? `${v.bairro} · ` : ""}{contagem(v.itens, "item", "itens")} · {v.pagamento || "sem parcela em aberto"}</small>
                    </span>
                    <b className="cel-ent-venda-val">{brl(v.total)}</b>
                  </label>
                  {on && sug && (
                    <label className="ent-receber">
                      <input type="checkbox" checked={n.receber[v.pedido_id] ?? true} onChange={(ev) => n.setReceber({ ...n.receber, [v.pedido_id]: ev.target.checked })} />
                      Receber {brl(v.a_receber_sugerido)} na entrega
                    </label>
                  )}
                </li>
              );
            })}
          </ul>
        </CorpoDaLista>
        {n.marcadas.length > 0 && (
          <p className="ent-total">
            <b>{n.marcadas.length}</b> {plural(n.marcadas.length, "venda", "vendas")} · <b className="num">{brl(n.total)}</b>
          </p>
        )}
      </div>
    </Folha>
  );
}

type Aba = "separar" | "rota";

function CampoCargaCelular({ id }: { id: string }) {
  const { data: me } = useMe();
  const e = me ? escopoDe(me) : undefined;
  const cargas = useCargas(e);
  const carga = cargas?.find((c) => c.id === id);
  const [aba, setAba] = useState<Aba | null>(null);
  const [mostrarMapa, setMostrarMapa] = useState(true);
  const atual: Aba = aba ?? (carga?.status === "separando" || carga?.status === "pronta" ? "separar" : "rota");
  const abas = useAbasTeclado<Aba>(["separar", "rota"], atual);

  if (!e || !cargas) return <div className="cel cel-ent"><EsqueletoLista /></div>;
  if (!carga) {
    return (
      <div className="cel cel-ent">
        <Empty icon={<Truck />} title="Carga não encontrada neste aparelho" text="Ela pode ter sido concluída ou cancelada. Volte à lista." action={<Link to="/campo/entregas" className="btn cel-bt">Voltar às entregas</Link>} />
      </div>
    );
  }
  const concluidas = carga.paradas.filter((p) => !paradaAberta(p)).length;

  return (
    <div className="cel cel-ent" data-testid="campo-carga" data-status={carga.status}>
      <RevisaoCelular e={e} />
      <div className="cel-ent-subtopo">
        <Link to="/campo/entregas" className="cel-ent-voltar">
          <ArrowLeft className="ic" aria-hidden="true" />Entregas
        </Link>
        <div className="cel-ent-subtitulo">
          <strong>Carga nº {carga.numero}</strong>
          <small>{STATUS_CARGA[carga.status]} · {concluidas} de {carga.paradas.length} {plural(carga.paradas.length, "concluída", "concluídas")}</small>
        </div>
        {carga.rota && atual === "rota" && (
          <button type="button" className="cel-topo-bt" aria-label="Mapa da rota" aria-pressed={mostrarMapa} onClick={() => setMostrarMapa((v) => !v)} data-testid="entregas-mapa-alternar">
            <MapTrifold aria-hidden="true" />
          </button>
        )}
      </div>
      {carga.status === "cancelada" ? (
        <Empty title="Carga cancelada" text="O escritório cancelou esta carga." />
      ) : (
        <>
          <div className="cel-ent-abas" role="tablist" aria-label="Passos da carga" {...abas.lista}>
            {([["separar", "Separar"], ["rota", "Rota"]] as const).map(([k, l]) => (
              <button key={k} type="button" role="tab" aria-selected={atual === k} onClick={() => setAba(k)} data-testid={`carga-aba-${k}`} {...abas.aba(k)}>{l}</button>
            ))}
          </div>
          {atual === "separar" ? (
            <SepararCelular e={e} carga={carga} aoRota={() => setAba("rota")} />
          ) : (
            <RotaCelular e={e} carga={carga} mostrarMapa={mostrarMapa} />
          )}
        </>
      )}
    </div>
  );
}

function SepararCelular({ e, carga, aoRota }: { e: Escopo; carga: Carga; aoRota: () => void }) {
  const toast = useToast();
  const s = useSepararCarga(e, carga, aoRota);
  const faltam = s.resumo.linhas - s.resumo.completas;
  const rotuloRota = faltam > 0 ? `${plural(faltam, "Pendente", "Pendentes")} ${nItensEntrega(faltam)}: ir para a rota` : "Ir para a rota";

  return (
    <section className="cel-ent-acoes-col">
      {!s.emRota && (
        <div className="cel-ent-acoes-par">
          <Button type="button" className="cel-bt primary" onClick={() => s.setLeitor(true)} data-testid="separar-bipar">
            <Barcode className="ic" aria-hidden="true" />Ler itens
          </Button>
          <Button type="button" className="cel-bt" onClick={() => void s.papel()} data-testid="separar-papel">
            <ClipboardText className="ic" aria-hidden="true" />Conferido no papel
          </Button>
        </div>
      )}
      <Button
        type="button"
        className="cel-bt largo"
        onClick={() => (navigator.onLine ? imprimirDocumento(`/imprimir/separacao?id=${carga.id}&formato=a4`, undefined, avisoPopupBloqueado(toast)) : toast("Sem conexão: a lista da carga precisa de internet", "erro"))}
        data-testid="separar-lista"
      >
        Lista da carga (todas as vendas)
      </Button>
      <p className="ent-prog cel-ent-progresso" role="status">
        <b className="num">{qtdTexto(s.resumo.feitas)}</b> de <b className="num">{qtdTexto(s.resumo.total)}</b> unidades · {s.resumo.completas} de {nItensEntrega(s.resumo.linhas)} {plural(s.resumo.linhas, "completa", "completas")}{carga.conferida_papel ? " · conferida no papel" : ""}
      </p>
      {carga.paradas.map((p) => (
        <Secao key={p.id} titulo={p.cliente_nome} resumo={`Venda nº ${p.numero_venda}`}>
          <ul className="cel-cartao lp-lista">
            {p.itens.map((i) => {
              const sep = Number(i.separado);
              const q = Number(i.quantidade);
              return (
                <LinhaProduto
                  key={i.id}
                  className={`lp-com-controle ${sep >= q ? "ok" : ""}`}
                  data-testid="separar-item"
                  foto={i.foto_id}
                  nome={<b>{i.nome}</b>}
                  secundaria={juntar(i.localizacao, i.variacao, sep >= q ? "separado" : `faltam ${qtdTexto(arred(q - sep, 3))}`)}
                  colunas={[
                    { titulo: "Pedido", valor: comUnidade(qtdTexto(q), i.unidade) },
                    {
                      titulo: "Separado",
                      valor: s.emRota ? qtdTexto(sep) : (
                        <span className="cp-stp ent-stp" role="group" aria-label={`Quantidade separada de ${nomeLinha(i)}`}>
                          <button type="button" aria-label="Diminuir um" onClick={() => s.ajustar(i.id, proximoSeparado(sep, q, -1))} disabled={sep <= 0}><Minus className="ic" /></button>
                          <b className="num" data-testid="separar-qtd">{qtdTexto(sep)}</b>
                          <button type="button" aria-label="Adicionar um" onClick={() => s.ajustar(i.id, proximoSeparado(sep, q, 1))} disabled={sep >= q}><Plus className="ic" /></button>
                        </span>
                      ),
                    },
                  ]}
                />
              );
            })}
            {p.itens.length === 0 && (
              <li className="cel-linha">
                <div className="cel-linha-alvo">
                  <span className="cel-linha-texto"><span className="cel-linha-sec">Apenas serviço: nenhum item a separar.</span></span>
                </div>
              </li>
            )}
          </ul>
        </Secao>
      ))}
      <p className="cp-nota">A separação registra apenas o que foi carregado no veículo: a venda, os valores e o estoque não são alterados.</p>
      <div className="ent-rodape">
        <button type="button" className="btn cel-bt primary largo" onClick={aoRota} data-testid="separar-ir-rota">
          {rotuloRota}<ArrowRight className="ic" aria-hidden="true" />
        </button>
      </div>
      <LeitorCodigo aberto={s.leitor} onFechar={() => s.setLeitor(false)} onNaoAchou={() => undefined} separacao={{ titulo: "Ler a carga", aoLer: s.lerCodigo }} />
      {s.confirmNode}
    </section>
  );
}

function RotaCelular({ e, carga, mostrarMapa }: { e: Escopo; carga: Carga; mostrarMapa: boolean }) {
  const toast = useToast();
  const avisar = useAvisarFalha();
  const [aberta, setAberta] = useState<{ id: string; tela: TelaParada } | null>(null);
  const proxima = carga.paradas.find(paradaAberta);
  const demais = carga.paradas.filter((p) => paradaAberta(p) && p !== proxima);
  const concluidas = carga.paradas.filter((p) => !paradaAberta(p));
  const parada = aberta ? carga.paradas.find((p) => p.id === aberta.id) : undefined;
  /** O número da parada na rota, o mesmo do marcador no mapa. */
  const numero = (p: Parada) => carga.paradas.indexOf(p) + 1;
  const rede = useRede();
  // erro-silencioso: falha do mapa com sinal aparece em ErroMapaEntregas; sem sinal não é erro
  const mapa = useMapaEntregas(!!carga.rota && rede.online);

  const sair = avisar(async () => {
    await registrar(e, carga.id, { tipo: "sair" });
    toast("Carga em rota de entrega");
  }, "Não foi possível registrar a saída da carga.");

  const registrarChegada = avisar(async (p: Parada) => {
    const ponto = await lerPonto();
    await registrar(e, carga.id, { tipo: "chegou", parada: p.id, ponto });
    setAberta({ id: p.id, tela: "resumo" });
  }, "Não foi possível registrar a chegada.");

  if (carga.status === "concluida") {
    const voltou = carga.paradas.filter((p) => p.status === "nao_entregue");
    return (
      <section className="cel-ent-acoes-col" data-testid="carga-concluida">
        <Empty
          icon={<Truck />}
          title="Carga concluída"
          text={`${contagem(carga.entregues, "entregue", "entregues")}${voltou.length ? ` · ${contagem(voltou.length, "voltou", "voltaram")} (${voltou.map((p) => `${p.cliente_nome}: ${p.motivo.toLowerCase()}`).join("; ")})` : ""}`}
        />
        {Number(carga.recebido) > 0 && (
          <dl className="cel-cartao cel-dados">
            <div><dt>Recebido na entrega</dt><dd>{brl(carga.recebido)}</dd></div>
          </dl>
        )}
        <Link to="/campo/entregas" className="btn cel-bt largo">Voltar às entregas</Link>
      </section>
    );
  }

  return (
    <section className="cel-ent-acoes-col">
      {!rede.online && (
        <p className="cp-offline" role="status">
          <Warning className="ic" aria-hidden="true" />Sem conexão: os registros ficam salvos no aparelho e são enviados automaticamente.
        </p>
      )}
      <p className="ent-sub" data-testid="carga-resumo">
        {contagem(carga.paradas.length, "parada", "paradas")} · {contagem(carga.entregues, "entregue", "entregues")}
        {Number(carga.a_receber) > 0 ? ` · a receber ${brl(carga.a_receber)}` : ""}
      </p>
      {carga.rota?.km != null && (
        <p className="ent-sub" data-testid="rota-resumo">
          <b className="num">{numeroAte(carga.rota.km, 3)} km</b> · {duracao(carga.rota.minutos ?? 0)} de direção
        </p>
      )}
      {carga.rota && <ErroMapaEntregas mapa={mapa} />}
      {carga.rota && mostrarMapa && mapa.data && (
        <Suspense fallback={<Spinner />}>
          <RotaCargaMapa
            carga={carga}
            tilesUrl={mapa.data.tiles_url}
            pmtilesUrl={mapa.data.pmtiles_url}
            atribuicao={mapa.data.atribuicao}
            altura={220}
            aoTocarParada={(pid) => pid !== "loja" && setAberta({ id: pid, tela: "resumo" })}
          />
        </Suspense>
      )}
      {carga.status !== "em_rota" && (
        <Button type="button" className="cel-bt primary largo" onClick={() => void sair()} data-testid="rota-sair">
          <Truck className="ic" aria-hidden="true" />Sair para entrega
        </Button>
      )}

      {proxima && (
        <article className="cel-ent-hero" data-testid="parada" data-status={proxima.status}>
          <button type="button" className="cel-ent-hero-topo" onClick={() => setAberta({ id: proxima.id, tela: "resumo" })}>
            <span className="cel-ent-hero-rotulo">
              Próxima entrega{proxima.trecho_km != null && proxima.trecho_km > 0 ? ` · ${numeroAte(proxima.trecho_km, 1)} km` : ""}
              {proxima.status === "chegou" ? " · No local" : ""}
            </span>
            <strong className="cel-ent-hero-nome">{proxima.cliente_nome}</strong>
            <span className="cel-ent-hero-meta">
              {proxima.endereco || "Sem endereço cadastrado"}
              {proxima.itens.length > 0 ? ` · ${nItensEntrega(proxima.itens.length)}` : ""}
            </span>
            {Number(proxima.a_receber) > 0 && (
              <span className="cel-ent-hero-meta">Cobrança na entrega: <b className="num">{brl(proxima.a_receber)}</b></span>
            )}
            {proxima.eta_min != null && (
              <span className="cel-ent-hero-meta" data-testid="parada-eta">{chegadaTexto(carga.saiu_em, proxima.eta_min)}</span>
            )}
          </button>
          {carga.status === "em_rota" && (
            <div className="cel-ent-hero-acoes">
              {proxima.status !== "chegou" ? (
                <Button type="button" className="cel-bt primary" onClick={() => void registrarChegada(proxima)} data-testid="parada-cheguei">
                  <MapPin className="ic" aria-hidden="true" />Registrar chegada
                </Button>
              ) : (
                <Button type="button" className="cel-bt primary" onClick={() => setAberta({ id: proxima.id, tela: "resumo" })} data-testid="parada-registrar-entrega">
                  <Check className="ic" aria-hidden="true" />Registrar entrega
                </Button>
              )}
              {proxima.navegar_url && (
                <a className="btn cel-bt" href={linkWeb(proxima.navegar_url)} target="_blank" rel="noreferrer" data-testid="parada-navegar">
                  <NavigationArrow className="ic" aria-hidden="true" />Navegar
                </a>
              )}
              {proxima.cliente_telefone && (
                <a className="btn cel-bt" href={`tel:${proxima.cliente_telefone.replace(/[^\d+]/g, "")}`}>
                  <Phone className="ic" aria-hidden="true" />Ligar
                </a>
              )}
            </div>
          )}
        </article>
      )}

      {demais.length > 0 && (
        <Secao titulo="Demais entregas" resumo={contagem(demais.length, "parada", "paradas")}>
          <ul className="cel-cartao">
            {demais.map((p) => (
              <li key={p.id} className="cel-linha" data-testid="parada" data-status={p.status}>
                <button type="button" className="cel-linha-alvo" onClick={() => setAberta({ id: p.id, tela: "resumo" })}>
                  <span className="cel-linha-texto">
                    <span className="cel-linha-titulo">{numero(p)}. {p.cliente_nome}</span>
                    <span className="cel-linha-sec">
                      {p.endereco || "Sem endereço cadastrado"}
                      {p.eta_min != null ? ` · ${chegadaTexto(carga.saiu_em, p.eta_min)}` : ""}
                    </span>
                  </span>
                  <span className="cel-linha-fim">
                    {Number(p.a_receber) > 0 ? (
                      <>
                        <span className="cel-situacao">A receber</span>
                        <span className="cel-linha-valor">{brl(p.a_receber)}</span>
                      </>
                    ) : (
                      <span className="cel-situacao">{nItensEntrega(p.itens.length)}</span>
                    )}
                    {p.status === "chegou" && <span className="cel-situacao" data-tom="info">No local</span>}
                    {p.status === "adiada" && <span className="cel-situacao" data-tom="aviso">Adiada</span>}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </Secao>
      )}

      {concluidas.length > 0 && (
        <Secao titulo="Entregas concluídas" resumo={contagem(concluidas.length, "entrega", "entregas")}>
          <ul className="cel-cartao">
            {concluidas.map((p) => {
              const entregue = p.status === "entregue";
              const sec = entregue
                ? [p.recebeu_nome ? `Recebido por ${p.recebeu_nome}` : "Entregue", horaEntrega(p.concluida_em)].filter(Boolean).join(" · ")
                : `Não entregue${p.motivo ? ` · ${p.motivo}` : ""}`;
              return (
                <li key={p.id} className="cel-linha" data-testid="parada" data-status={p.status}>
                  <button type="button" className="cel-linha-alvo" onClick={() => setAberta({ id: p.id, tela: "resumo" })}>
                    {entregue ? (
                      <CheckCircle className="cel-ent-ic ok" weight="fill" aria-hidden="true" />
                    ) : (
                      <WarningCircle className="cel-ent-ic erro" weight="fill" aria-hidden="true" />
                    )}
                    <span className="cel-linha-texto">
                      <span className="cel-linha-titulo">{numero(p)}. {p.cliente_nome}</span>
                      <span className="cel-linha-sec">{sec}</span>
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        </Secao>
      )}

      {parada && aberta && (
        <ParadaFolha e={e} carga={carga} parada={parada} telaInicial={aberta.tela} onFechar={() => setAberta(null)} />
      )}
    </section>
  );
}

type TelaParada = "resumo" | "prova" | "falhou";

function ParadaFolha({ e, carga, parada, telaInicial, onFechar }: { e: Escopo; carga: Carga; parada: Parada; telaInicial: TelaParada; onFechar: () => void }) {
  const [tela, setTela] = useState<TelaParada>(telaInicial);
  const [leitor, setLeitor] = useState(false);
  const toast = useToast();
  const avisar = useAvisarFalha();
  const aberta = paradaAberta(parada);
  const emRota = carga.status === "em_rota" || carga.status === "pronta" || carga.status === "separando";

  const adiar = avisar(async () => {
    await registrar(e, carga.id, { tipo: "adiar", parada: parada.id, ponto: await lerPonto() });
    toast("Parada adiada para o fim da rota");
    onFechar();
  }, "Não foi possível adiar a parada.");

  // Conferir código pela câmera na parada: verifica se o código pertence aos itens desta entrega
  const conferirCodigoParada = (lido: string) => {
    const paradaUnica: Carga = { ...carga, paradas: [parada] };
    const r = acharLinha(paradaUnica, lido);
    if (!r.conhecido) return { ok: false, texto: `Código ${r.codigo} não pertence à venda nº ${parada.numero_venda}.` };
    const item = r.linha?.ref ?? parada.itens.find((i) => i.codigo_barras === r.codigo);
    return { ok: true, texto: item ? `Confirmado: ${nomeLinha(item)} (${qtdTexto(Number(item.quantidade))})` : `Código ${r.codigo} confirmado na venda.` };
  };

  return (
    <>
      <Folha
        aberta
        onFechar={onFechar}
        titulo={tela === "prova" ? "Prova de entrega" : tela === "falhou" ? "Não entregue" : parada.cliente_nome}
      >
        {tela === "prova" ? (
          <ProvaCelular e={e} carga={carga} parada={parada} onVoltar={() => setTela("resumo")} onFim={onFechar} />
        ) : tela === "falhou" ? (
          <FalhouCelular e={e} carga={carga} parada={parada} onVoltar={() => setTela("resumo")} onFim={onFechar} />
        ) : (
          <div className="ent-ps">
            {Number(parada.a_receber) > 0 && (
              <p className="ent-receber-faixa">
                <b>Cobrança na entrega</b>
                <b className="num">{brl(parada.a_receber)}</b>
              </p>
            )}
            <dl className="cel-cartao cel-dados">
              <div><dt>Venda</dt><dd>nº {parada.numero_venda}</dd></div>
              <div><dt>Itens</dt><dd>{nItensEntrega(parada.itens.length)}</dd></div>
              <div><dt>Total da venda</dt><dd>{brl(parada.total_venda)}</dd></div>
              <div><dt>Endereço</dt><dd>{parada.endereco || "Sem endereço cadastrado"}</dd></div>
            </dl>
            {parada.porta_lat != null && (
              <p className="ent-porta"><MapPin className="ic" aria-hidden="true" />Ponto de entrega salvo: o mapa passa a indicar este local.</p>
            )}
            {(parada.navegar_url || parada.cliente_telefone) && aberta && (
              <div className="cel-atalhos">
                {parada.navegar_url && (
                  <a className="btn cel-bt" href={linkWeb(parada.navegar_url)} target="_blank" rel="noreferrer">
                    <NavigationArrow className="ic" aria-hidden="true" />Navegar
                  </a>
                )}
                {parada.cliente_telefone && (
                  <a className="btn cel-bt" href={`tel:${parada.cliente_telefone.replace(/[^\d+]/g, "")}`}>
                    <Phone className="ic" aria-hidden="true" />Ligar
                  </a>
                )}
              </div>
            )}
            {aberta && emRota ? (
              <div className="cel-ent-folha-acoes">
                <Button type="button" className="cel-bt primary largo" onClick={() => setTela("prova")} data-testid="parada-entregue">
                  <Check className="ic" aria-hidden="true" />Entregue
                </Button>
                {parada.itens.length > 0 && (
                  <Button type="button" className="cel-bt largo" onClick={() => setLeitor(true)} data-testid="parada-ler-codigo">
                    <Barcode className="ic" aria-hidden="true" />Conferir código pela câmera
                  </Button>
                )}
                <Button type="button" className="cel-bt largo" onClick={() => setTela("falhou")} data-testid="parada-falhou">
                  <X className="ic" aria-hidden="true" />Não entregue
                </Button>
                <Button type="button" className="cel-bt largo" onClick={() => void adiar()} data-testid="parada-adiar">
                  <ClockCountdown className="ic" aria-hidden="true" />Adiar para mais tarde
                </Button>
              </div>
            ) : (
              <p className="ent-ps-info">
                {STATUS_PARADA[parada.status]}
                {parada.recebeu_nome ? ` · recebeu ${parada.recebeu_nome}` : ""}
                {parada.motivo ? ` · ${parada.motivo}` : ""}
              </p>
            )}
          </div>
        )}
      </Folha>
      <LeitorCodigo aberto={leitor} onFechar={() => setLeitor(false)} onNaoAchou={() => undefined} separacao={{ titulo: `Conferir venda nº ${parada.numero_venda}`, aoLer: conferirCodigoParada }} />
    </>
  );
}

function ProvaCelular({ e, carga, parada, onVoltar, onFim }: { e: Escopo; carga: Carga; parada: Parada; onVoltar: () => void; onFim: () => void }) {
  const toast = useToast();
  const avisar = useAvisarFalha();
  const prova = useProvaEntrega(parada.a_receber);
  const confirmar = avisar(
    () =>
      prova.confirmar(async (dados) => {
        const acao: Acao = { tipo: "entregar", parada: parada.id, ...dados, ponto: await lerPonto() };
        await registrar(e, carga.id, acao);
        toast("Entrega registrada");
        onFim();
      }),
    "Não foi possível registrar a entrega.",
  );

  return (
    <div className="ent-prova" data-testid="prova">
      <CamposProva prova={prova} variante="campo" />
      <div className="assin-rodape cel-ent-folha-rodape">
        <Button type="button" className="cel-bt" onClick={onVoltar} disabled={prova.salvando}>Voltar</Button>
        <ConfirmarProva prova={prova} type="button" onClick={() => void confirmar()} />
      </div>
    </div>
  );
}

function FalhouCelular({ e, carga, parada, onVoltar, onFim }: { e: Escopo; carga: Carga; parada: Parada; onVoltar: () => void; onFim: () => void }) {
  const f = useFalhaEntrega(e, carga, parada, onFim);
  const opcoesMotivo = MOTIVOS_NAO_ENTREGUE.map((m) => ({ valor: m, rotulo: m }));
  return (
    <div className="ent-prova" data-testid="falhou">
      <p className="ent-rot">Descrição do problema</p>
      <Pilulas rotulo="Motivo" opcoes={opcoesMotivo} valor={f.motivo || null} aoEscolher={(v) => f.setMotivo(v)} />
      <label className="btn cel-bt ent-foto-btn">
        <Camera className="ic" aria-hidden="true" />{f.foto ? "Foto anexada · alterar" : "Foto da porta fechada (opcional)"}
        <input type="file" accept="image/*" capture="environment" hidden onChange={(ev) => void f.trocarFoto(ev.target.files?.[0])} data-testid="falhou-foto" />
      </label>
      <p className="ent-rot">Próximo passo</p>
      <div className="ent-opcoes" role="radiogroup" aria-label="Destino da mercadoria" {...radiosTeclado()}>
        {([["tentar_hoje", "Tentar novamente hoje", "Transferido para o fim da rota"], ["voltar", "Retornar com a mercadoria", "Será incluída em uma próxima carga"]] as const).map(([k, a, b]) => (
          <button key={k} type="button" role="radio" aria-checked={f.depois === k} className={f.depois === k ? "on" : ""} onClick={() => f.setDepois(k)}>
            <b>{a}</b>
            <small>{b}</small>
          </button>
        ))}
      </div>
      <div className="assin-rodape cel-ent-folha-rodape">
        <Button type="button" className="cel-bt" onClick={onVoltar} disabled={f.salvando}>Voltar</Button>
        <Button type="button" className="cel-bt primary" carregando={f.salvando} disabled={!f.motivo || f.salvando} onClick={() => void f.registrarFalha()} data-testid="falhou-registrar">Registrar</Button>
      </div>
    </div>
  );
}
