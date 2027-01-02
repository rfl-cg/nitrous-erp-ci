import { ArrowsLeftRight, CheckCircle, ClockCountdown, Info, Warning, WifiSlash } from "@phosphor-icons/react";
import { createContext, lazy, Suspense, useState, type ReactNode } from "react";
import { msgErroSimples } from "../../lib/erro";
import { avisarFalhaDaSubida, MSG_SUSPENSO, useEnvioSuspenso } from "../../lib/offline/envio";
import { brl, diaHoraBR } from "../../lib/format";
import { enderecoPrincipal, telefoneDe } from "../../lib/pessoa";
import type { Escopo } from "../../lib/offline/armazem";
import { filaCampo, type ItemFila } from "../../lib/offline/fila";
import { useRede } from "../../lib/offline/rede";
import { Sheet, useConfirm, useToast } from "../../ui/ui";
import { dataBRd } from "../vendas/comum";
import type { RascunhoCampo } from "./carrinho";
import type { CorpoLeitura } from "./contagem-fila";
import { descartarTentativa, recusaDefinitiva } from "./exec-local";
import type { CorpoRecusado } from "./ExecucaoRecusada";
import { totalDe, useRascunhos } from "./guardados";
import { checkinNaFila, criarClienteMesmoAssim, dependentesDoCheckin, descartarCheckin, descartarCliente, limparResultados, pedidosDoCliente, resumoFila, subirFilaDoCampo, usarCadastroExistente, useFila, useResultados, type CorpoClienteFila, type CorpoPedidoFila, type DadosDuplicado, type ResultadoSincronia, type TipoResultado } from "./fila-campo";
import { textoDescartarCheckin, textoDescartarCliente } from "./fila-campo-regras";
import { ehIOS } from "../../lib/ios";
import "./sincronia.css";

/** Abre a folha «Sincronização», que é do `Layout`: para uma tela do Modo vendedor apontar o que ficou na fila («Hoje» no celular). */
export const AbrirFilaDoCampo = createContext<() => void>(() => undefined);

// o passo a passo do cliente só carrega quando há um cadastro recusado para corrigir (o chunk é do campo: vale sem sinal)
const CorrigirCliente = lazy(() => import("./CadastroRapidoCliente").then((m) => ({ default: m.CorrigirClienteDaFila })));
const ExecucaoRecusada = lazy(() => import("./ExecucaoRecusada").then((m) => ({ default: m.ExecucaoRecusadaSheet })));

/** iOS: o Safari pode apagar os dados de um site que fica uns 7 dias sem uso. O que está só no aparelho (fila, rascunhos) é o que mais pesa. */
export const NotaIOS = () =>
  ehIOS() ? (
    <p className="cp-nota" data-testid="campo-nota-ios">
      <Info className="ic" /> <span>No iPhone e no iPad, o Safari pode excluir os dados deste aplicativo se ele ficar cerca de 7 dias sem ser aberto. Instale o aplicativo na tela de início e envie os pedidos salvos assim que houver conexão.</span>
    </p>
  ) : null;

/** A contagem do que espera na fila: pedidos e cadastros de cliente que precisam de você. */
export function useContagemFila(e: Escopo | undefined) {
  const itens = useFila(e);
  return { itens, ...resumoFila(itens) };
}

/**
 * Faixa de aviso sob o topo, nas telas do campo (o segundo dos três lugares do «sem sinal»; os outros são o ícone do topo e o contador da aba).
 * Sem sinal: âmbar, diz que nada se perde. Com sinal e cadastro de cliente a decidir: pede a decisão. Com sinal e fila andando: mostra o envio.
 */
export function FaixaSincronia({ e, onAbrir, testid = "campo-faixa-sem-sinal" }: { e: Escopo; onAbrir: () => void; testid?: string }) {
  const rede = useRede();
  const suspenso = useEnvioSuspenso();
  const { itens, pedidos, clientes, visitas, decisoes } = useContagemFila(e);
  // dos cadastros parados, os que já existem no sistema pedem decisão; os demais foram recusados e pedem correção ou descarte
  const recusados = itens.filter((i) => i.tipo === "cliente" && i.estado === "revisao" && !i.dados).length;
  const aDecidir = decisoes - recusados;
  const guardados = pedidos + clientes + visitas;
  if (!rede.online) {
    return (
      <div className="cp-strip w" role="status" data-testid={testid}>
        <WifiSlash className="ic" />
        <span>
          <b>Sem conexão.</b>{" "}
          {pedidos + visitas > 0 ? `${[pedidos > 0 ? `${pedidos} ${pedidos === 1 ? "pedido" : "pedidos"}` : "", visitas > 0 ? `${visitas} ${visitas === 1 ? "check-in" : "check-ins"}` : ""].filter(Boolean).join(" e ")} ${pedidos + visitas === 1 ? "salvo neste aparelho. Ele é enviado automaticamente" : "salvos neste aparelho. Eles são enviados automaticamente"} após a reconexão.` : "É possível continuar vendendo: os registros ficam salvos neste aparelho e são enviados após a reconexão."}
        </span>
        {guardados > 0 && (
          <button type="button" className="btn ghost" onClick={onAbrir} data-testid="campo-faixa-abrir">
            Ver fila
          </button>
        )}
      </div>
    );
  }
  // SEG-77: uma frase só, e ela vale também para a assinatura que espera fora da fila
  if (suspenso) {
    return (
      <div className="cp-strip i" role="status" data-testid="campo-envio-suspenso">
        <ClockCountdown className="ic" />
        <span>{MSG_SUSPENSO}</span>
        {guardados > 0 && (
          <button type="button" className="btn ghost" onClick={onAbrir} data-testid="campo-faixa-abrir">
            Ver fila
          </button>
        )}
      </div>
    );
  }
  if (aDecidir > 0) {
    return (
      <button type="button" className="cp-strip w" onClick={onAbrir} data-testid="campo-faixa-decisao">
        <Warning className="ic" />
        <span>
          <b>{aDecidir === 1 ? "1 cliente novo" : `${aDecidir} clientes novos`}</b> já {aDecidir === 1 ? "existe" : "existem"} no sistema. Toque para decidir.
        </span>
      </button>
    );
  }
  if (recusados > 0) {
    return (
      <button type="button" className="cp-strip w" onClick={onAbrir} data-testid="campo-faixa-recusado">
        <Warning className="ic" />
        <span>
          <b>{recusados === 1 ? "1 cliente novo" : `${recusados} clientes novos`}</b> {recusados === 1 ? "foi recusado" : "foram recusados"} pelo sistema. Toque para corrigir.
        </span>
      </button>
    );
  }
  if (guardados > 0) {
    return (
      <button type="button" className="cp-strip i" onClick={onAbrir} data-testid="campo-faixa-enviando">
        <ClockCountdown className="ic" />
        <span>
          <b>Enviando…</b> {pedidos === 1 ? "1 pedido" : `${pedidos} pedidos`} {clientes > 0 ? `e ${clientes === 1 ? "1 cliente novo" : `${clientes} clientes novos`} ` : ""}{visitas > 0 ? `e ${visitas === 1 ? "1 check-in" : `${visitas} check-ins`} ` : ""}na fila.
        </span>
      </button>
    );
  }
  return null;
}

const ICONE: Record<TipoResultado, { classe: string; icone: ReactNode }> = {
  enviado: { classe: "ok", icone: <CheckCircle className="ic" /> },
  cliente: { classe: "ok", icone: <CheckCircle className="ic" /> },
  ligado: { classe: "inf", icone: <ArrowsLeftRight className="ic" /> },
  revisao: { classe: "bad", icone: <Warning className="ic" /> },
};

function Linha({ classe, icone, titulo, detalhe, acao, testid }: { classe: string; icone: ReactNode; titulo: string; detalhe: string; acao?: ReactNode; testid?: string }) {
  return (
    <li className="cp-sync" data-testid={testid}>
      <span className={`cp-sync-ic ${classe}`} aria-hidden>{icone}</span>
      <div className="cp-sync-tx">
        <b>{titulo}</b>
        <small>{detalhe}</small>
      </div>
      {acao}
    </li>
  );
}

/** Pedidos que ainda estão «na fila»: o nome e o total vêm do rascunho. */
const doRascunho = (rs: RascunhoCampo[], i: ItemFila) => rs.find((r) => r.id === (i.corpo as CorpoPedidoFila).rascunho_id);

/**
 * «Sinal de volta · enviando»: o resultado por pedido (enviado, cliente ligado ao cadastro existente, precisa de revisão) e o que ainda espera.
 * Cada pedido é uma linha; o que o sistema recusa nunca some, vai para «Para conferir» na lista de pedidos.
 */
export function SincroniaSheet({ e, aberto, onFechar, onDecidir, onRevisar }: { e: Escopo; aberto: boolean; onFechar: () => void; onDecidir: (i: ItemFila) => void; onRevisar: () => void }) {
  const rede = useRede();
  const fila = useFila(e);
  const { confirm, node } = useConfirm();
  const toast = useToast();
  // conclusão da agenda, execução e check-in/out de sistema mais antigo: insistir ou desistir, como nas entregas e nos pedidos
  // `antes`: o envio de que este depende (o check-in do check-out) volta para a fila junto
  const reenviar = async (id: string, antes?: string) => {
    if (antes) await filaCampo(e).reenviar(antes);
    await filaCampo(e).reenviar(id);
    await subirFilaDoCampo(e);
  };
  const falhou = (x: unknown) => toast(msgErroSimples(x, "Não foi possível descartar agora. Os dados salvos no aparelho foram mantidos."), "erro");
  const perguntar = async (titulo: string, texto: string, feito: () => Promise<void>) => {
    if (await confirm(titulo, texto, "Descartar", true)) await feito();
  };
  const descartarEnvio = (id: string) => perguntar("Descartar o envio?", "Ele será excluído deste aparelho e não será enviado ao sistema.", () => filaCampo(e).descartar(id));
  const descartarCadastro = async (i: ItemFila) => {
    const c = i.corpo as CorpoClienteFila;
    await perguntar("Descartar o cadastro?", textoDescartarCliente(c.input.nome, await pedidosDoCliente(e, c.temp_id)), () => descartarCliente(e, i));
  };
  const descartarVisita = async (i: ItemFila) => {
    const v = i.corpo as { cliente_nome?: string };
    await perguntar("Descartar o check-in?", textoDescartarCheckin(v.cliente_nome ?? "Cliente", await dependentesDoCheckin(e, i)), async () => {
      await descartarCheckin(e, i);
      // a execução que ficou, sem a ligação com a visita, já pode subir
      void subirFilaDoCampo(e).catch((x) => avisarFalhaDaSubida(x, toast));
    });
  };
  // a execução recusada que o vendedor abriu para ler as respostas
  const [lendo, setLendo] = useState<string | null>(null);
  const lida = fila.find((i) => i.id === lendo);
  // recusada em definitivo (CAMPO-04): descartar leva a tentativa inteira, com as fotos que ainda não tinham saído da fila
  const descartarExecucao = (i: ItemFila) =>
    recusaDefinitiva(i)
      ? perguntar("Descartar a execução?", "As respostas e as fotos desta tentativa serão excluídas deste aparelho e não serão enviadas ao sistema.", () => descartarTentativa(e, i))
      : descartarEnvio(i.id);
  // o que o sistema recusou tem saída: corrigir (quando há o que corrigir), insistir (quando pode dar certo) ou descartar
  const recusadoAcoes = (id: string, { antes, corrigir, descartar, ver, insistir = true }: { antes?: string; corrigir?: () => void; descartar?: () => Promise<void>; ver?: () => void; insistir?: boolean } = {}) => (
    <span className="cp-sync-recusado">
      {corrigir && <button type="button" className="btn sm" onClick={corrigir} data-testid="campo-sincronia-corrigir">Corrigir</button>}
      {ver && <button type="button" className="btn sm" onClick={ver} data-testid="campo-sincronia-ver">Ver respostas</button>}
      {insistir && <button type="button" className="btn sm" onClick={() => void reenviar(id, antes).catch((x) => avisarFalhaDaSubida(x, toast))}>Tentar novamente</button>}
      <button type="button" className="btn sm ghost danger" onClick={() => void (descartar ? descartar() : descartarEnvio(id)).catch(falhou)}>Descartar</button>
    </span>
  );
  const resultados = useResultados(e);
  const { rascunhos } = useRascunhos();
  const feitos = resultados.length;
  const total = feitos + fila.length;
  const revisoes = resultados.filter((r) => r.tipo === "revisao").length;
  const fechar = () => {
    void limparResultados(e);
    onFechar();
  };
  const titulo = !rede.online ? "Fila de envio" : fila.length ? "Conexão restabelecida · enviando" : "Sincronização";
  return (
    <Sheet open={aberto} onClose={fechar} title={titulo}>
      <div className="cp-sync-fl" data-testid="campo-sincronia">
        <p className="cp-nota" data-testid="campo-sincronia-progresso">{total === 0 ? "Nada na fila." : `${feitos} de ${total} processados`}</p>
        {total > 0 && (
          <div className="cp-prog" aria-hidden>
            {Array.from({ length: total }, (_, i) => <i key={i} className={i < feitos ? "on" : ""} />)}
          </div>
        )}
        <ul className="cp-sync-lista">
          {resultados.map((r: ResultadoSincronia) => (
            <Linha key={r.id} {...ICONE[r.tipo]} titulo={r.titulo} detalhe={r.detalhe} testid={`campo-sincronia-${r.tipo}`} />
          ))}
          {fila.map((i) => {
            if (i.tipo === "cliente") {
              const c = i.corpo as CorpoClienteFila;
              const dup = i.estado === "revisao" && !!i.dados;
              const recusado = i.estado === "revisao" && !i.dados;
              return (
                <Linha
                  key={i.id}
                  classe={dup || recusado ? "bad" : "wait"}
                  icone={dup || recusado ? <Warning className="ic" /> : <ClockCountdown className="ic" />}
                  titulo={`${c.input.nome} · cliente novo`}
                  detalhe={dup ? "Já existe no sistema (mesmo CPF/CNPJ). Precisa da sua decisão." : recusado ? (i.erro ?? "O sistema recusou o cadastro.") : "Na fila: enviado antes do pedido."}
                  acao={dup ? <button type="button" className="btn primary cp-sync-bt" onClick={() => onDecidir(i)} data-testid="campo-sincronia-decidir">Revisar</button> : recusado ? recusadoAcoes(i.id, { corrigir: () => onDecidir(i), descartar: () => descartarCadastro(i) }) : undefined}
                  testid="campo-sincronia-na-fila"
                />
              );
            }
            if (i.tipo === "prospeccao") {
              const p = i.corpo as { nome: string };
              const revisar = i.estado === "revisao";
              return <Linha key={i.id} classe={revisar ? "bad" : "wait"} icone={revisar ? <Warning className="ic" /> : <ClockCountdown className="ic" />}
                titulo={`${p.nome} · prospecção`} detalhe={revisar ? (i.erro ?? "Abra Prospecção para revisar.") : "Na fila para enviar."} testid="campo-sincronia-na-fila" />;
            }
            if (i.tipo === "visita") {
              const v = i.corpo as { cliente_nome?: string };
              const recusada = i.estado === "revisao";
              return <Linha key={i.id} classe={recusada ? "bad" : "wait"} icone={recusada ? <Warning className="ic" /> : <ClockCountdown className="ic" />} titulo={`${v.cliente_nome ?? "Cliente"} · check-in`} detalhe={recusada ? (i.erro ?? "O sistema recusou o check-in.") : "Na fila para enviar."} acao={recusada ? recusadoAcoes(i.id, { descartar: () => descartarVisita(i) }) : undefined} testid="campo-sincronia-na-fila" />;
            }
            if (i.tipo === "checkout") {
              const v = i.corpo as { cliente_nome?: string };
              const checkin = checkinNaFila(fila, i);
              const presa = checkin?.estado === "revisao"; // espera o check-in que o sistema recusou
              const recusada = presa || i.estado === "revisao";
              return <Linha key={i.id} classe={recusada ? "bad" : "wait"} icone={recusada ? <Warning className="ic" /> : <ClockCountdown className="ic" />} titulo={`${v.cliente_nome ?? "Cliente"} · check-out`} detalhe={presa ? "O check-in desta visita não foi aceito. O check-out é enviado depois dele." : recusada ? (i.erro ?? "O sistema recusou o check-out.") : "Na fila para enviar."} acao={recusada ? recusadoAcoes(i.id, { antes: presa ? checkin?.id : undefined }) : undefined} testid="campo-sincronia-na-fila" />;
            }
            if (i.tipo === "visita_ditada") {
              const v = i.corpo as { cliente_nome?: string };
              const recusada = i.estado === "revisao";
              return <Linha key={i.id} classe={recusada ? "bad" : "wait"} icone={recusada ? <Warning className="ic" /> : <ClockCountdown className="ic" />} titulo={`${v.cliente_nome ?? "Cliente"} · visita ditada`} detalhe={recusada ? (i.erro ?? "O sistema recusou a fala.") : "Na fila: a fala é interpretada após a reconexão, para sua conferência no check-out."} acao={recusada ? <button type="button" className="btn sm" onClick={() => void filaCampo(e).descartar(i.id)}>Descartar</button> : undefined} testid="campo-sincronia-na-fila" />;
            }
            if (i.tipo === "execucao" || i.tipo === "execucao-foto") {
              const nomeCli = (i.corpo as { _cliente_nome?: string })._cliente_nome;
              const recusada = i.estado === "revisao";
              return <Linha key={i.id} classe={recusada ? "bad" : "wait"} icone={recusada ? <Warning className="ic" /> : <ClockCountdown className="ic" />} titulo={i.tipo === "execucao" ? `${nomeCli ?? "Cliente"} · execução no ponto de venda` : nomeCli ? `${nomeCli} · foto da gôndola` : "Foto da gôndola"} detalhe={recusada ? (i.erro ?? "O sistema recusou o envio.") : "Na fila para enviar."} acao={recusada ? recusadoAcoes(i.id, i.tipo === "execucao" ? { ver: (i.corpo as CorpoRecusado)._vista ? () => setLendo(i.id) : undefined, insistir: !recusaDefinitiva(i), descartar: () => descartarExecucao(i) } : {}) : undefined} testid="campo-sincronia-na-fila" />;
            }
            if (i.tipo === "agenda") {
              const recusada = i.estado === "revisao";
              return <Linha key={i.id} classe={recusada ? "bad" : "wait"} icone={recusada ? <Warning className="ic" /> : <ClockCountdown className="ic" />} titulo="Tarefa ou retorno concluído" detalhe={recusada ? (i.erro ?? "O sistema recusou a conclusão. Abra a Agenda para conferir.") : "Na fila para enviar."} acao={recusada ? recusadoAcoes(i.id) : undefined} testid="campo-sincronia-na-fila" />;
            }
            if (i.tipo === "contagem") {
              const c = i.corpo as CorpoLeitura;
              return <Linha key={i.id} classe={i.estado === "revisao" ? "bad" : "wait"} icone={i.estado === "revisao" ? <Warning className="ic" /> : <ClockCountdown className="ic" />} titulo={`${c._nome} · contagem`} detalhe={i.estado === "revisao" ? (i.erro ?? "O sistema recusou a leitura.") : `Contagem de ${c._qtd_tela} · na fila`} testid="campo-sincronia-na-fila" />;
            }
            const r = doRascunho(rascunhos, i);
            return <Linha key={i.id} classe="wait" icone={<ClockCountdown className="ic" />} titulo={r?.cliente?.nome ?? "Pedido"} detalhe={`Na fila${r ? ` · ${brl(totalDe(r))}` : ""}`} testid="campo-sincronia-na-fila" />;
          })}
        </ul>
        {!rede.online && fila.length > 0 && <p className="cp-nota">Sem conexão: estes itens são enviados automaticamente, em ordem, após a reconexão.</p>}
        <NotaIOS />
        <div className="cp-sync-ac">
          {revisoes > 0 && (
            <button type="button" className="btn primary" onClick={() => (fechar(), onRevisar())} data-testid="campo-sincronia-revisar">
              Revisar {revisoes === 1 ? "1 pedido" : `${revisoes} pedidos`}
            </button>
          )}
          <button type="button" className="btn" onClick={fechar} data-testid="campo-sincronia-fechar">Fechar</button>
        </div>
      </div>
      {lida && (
        <Suspense fallback={null}>
          <ExecucaoRecusada fila={fila} item={lida} onDescartar={() => void descartarExecucao(lida).catch(falhou)} onFechar={() => setLendo(null)} />
        </Suspense>
      )}
      {node}
    </Sheet>
  );
}

const quando = (iso?: string) => diaHoraBR(iso, { vazio: "" });

/**
 * O cadastro parado que o vendedor abriu na fila: o recusado vai para a correção; o duplicado mostra
 * «Este cliente já existe»: o cadastro feito sem sinal e o que já está no sistema, lado a lado. A saída segura vem em primeiro:
 * os pedidos passam a apontar para o cadastro existente, sem criar duplicado e sem alterar nada no sistema. «Criar mesmo assim» só aparece
 * quando a empresa aceita documento repetido.
 */
export function ClienteDuplicadoSheet({ e, item, onFechar }: { e: Escopo; item: ItemFila | null; onFechar: () => void }) {
  const toast = useToast();
  const { rascunhos } = useRascunhos();
  const [ocupado, setOcupado] = useState(false);
  const d = item?.dados as DadosDuplicado | undefined;
  const c = item?.corpo as CorpoClienteFila | undefined;
  const novo = c?.input;
  const doAparelho = novo ? telefoneDe(novo) : "";
  const end = enderecoPrincipal(novo?.enderecos);
  const pedidos = c ? rascunhos.filter((r) => r.cliente?.id === c.temp_id && (r.estado === "na_fila" || r.estado === "pronto" || r.estado === "rascunho")) : [];
  const executar = async (f: () => Promise<void>, msg: string) => {
    setOcupado(true);
    try {
      await f();
      toast(msg);
      onFechar();
    } catch (x) {
      toast(msgErroSimples(x, "Não foi possível concluir agora. Tente novamente."), "erro"); // ROB-104: a rodada que lançou não vira rejeição solta
    } finally {
      setOcupado(false);
    }
  };
  // sem os dados do duplicado, o item aberto é o cadastro recusado: abre o passo a passo preenchido para corrigir
  if (item && !d) {
    return (
      <Suspense fallback={null}>
        <CorrigirCliente e={e} item={item} onFechar={onFechar} />
      </Suspense>
    );
  }
  return (
    <Sheet open={!!item && !!d} onClose={onFechar} title="Este cliente já existe">
      {item && d && c && novo && (
        <div className="cp-dup" data-testid="campo-cliente-duplicado">
          <p className="cp-dup-av"><Warning className="ic" /><span>O CPF/CNPJ <b className="mono">{d.existente.documento_formatado || d.existente.documento}</b>, cadastrado por você sem conexão, já existe no sistema. Não será criado um duplicado.</span></p>
          <div className="cp-cmp">
            <div>
              <small>Cadastrado no aparelho</small>
              <b data-testid="campo-dup-aparelho">{novo.nome}</b>
              {quando(item.criado_em)}<br />
              {doAparelho && <>Tel. {doAparelho}<br /></>}
              {[end?.bairro, end?.cidade].filter(Boolean).join(" · ")}
            </div>
            <div className="on">
              <small>Já no sistema</small>
              <b data-testid="campo-dup-sistema">{d.existente.razao_social && d.existente.razao_social !== d.existente.nome ? d.existente.razao_social : d.existente.nome}</b>
              {d.existente.criado_em ? `Desde ${dataBRd(d.existente.criado_em.slice(0, 10))}` : ""}<br />
              {telefoneDe(d.existente) && <>Tel. {telefoneDe(d.existente)}<br /></>}
              {[d.existente.cidade, d.existente.uf].filter(Boolean).join(" / ")}
            </div>
          </div>
          <p className="cp-nota"><Info className="ic" /><span>{pedidos.length > 0 ? `${pedidos.length === 1 ? "O pedido é vinculado" : `Os ${pedidos.length} pedidos são vinculados`} ao cadastro existente.` : "Pedidos deste cliente serão vinculados ao cadastro existente."} Nenhum dado é perdido e o cadastro do sistema não é alterado.</span></p>
          <div className="cp-dup-ac">
            <button type="button" className="btn primary" autoFocus disabled={ocupado} onClick={() => void executar(() => usarCadastroExistente(e, item), "Pedido vinculado ao cadastro existente")} data-testid="campo-dup-usar">
              Usar o cadastro existente
            </button>
            <a className="btn" href={`/cadastros/clientes/${d.existente.id}`} target="_blank" rel="noreferrer">Abrir o cadastro do sistema</a>
            {d.pode_criar_mesmo_assim && (
              <button type="button" className="btn ghost" disabled={ocupado} onClick={() => void executar(() => criarClienteMesmoAssim(e, item), "Novo cadastro será enviado")} data-testid="campo-dup-criar">
                Criar mesmo assim
              </button>
            )}
          </div>
        </div>
      )}
    </Sheet>
  );
}
