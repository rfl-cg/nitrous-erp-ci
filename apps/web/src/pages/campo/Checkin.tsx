import { MapPin, Warning } from "@phosphor-icons/react";
import { useEffect, useRef, useState } from "react";
import { Spinner, useToast } from "../../ui/ui";
import { FolhaCelular } from "./FolhaCelular";
import { FotoFachada } from "./FotoFachada";
import type { Escopo } from "../../lib/offline/armazem";
import { avaliar, enfileirarVisita, juntarMotivos, lerPosicao, rotuloMotivo, type ConfigRotas, type ErroGps, type ItemChecklist, type ParadaRota, type Posicao } from "./rota-local";
import { Motivos, ProximaVisita } from "./campos-visita";
import { msgErro } from "../../lib/erro";
import { distanciaCurta } from "../../lib/numeros";

/** Para quem é o check-in: uma parada da rota ou um cliente fora da rota (sem ponto conhecido aqui). */
export type AlvoCheckin = { cliente_id: string; nome: string; rota_id?: string | null; parada?: Pick<ParadaRota, "lat" | "lng" | "raio_m"> | null };

const ERRO_GPS: Record<ErroGps, string> = {
  negado: "O GPS está desativado para este aplicativo. Ative a localização nas configurações do navegador ou registre mesmo assim: a visita ficará contestada.",
  indisponivel: "Não foi possível obter o GPS agora. Tente novamente ou registre mesmo assim: a visita ficará contestada.",
  tempo: "O GPS excedeu o tempo de resposta. Tente novamente, de preferência ao ar livre, ou registre mesmo assim: a visita ficará contestada.",
};

/**
 * Check-in da visita (LX-05): lê o GPS uma vez, diz a que distância do cliente a pessoa está e registra a visita. A prova MARCA e
 * nunca bloqueia: fora do raio, GPS impreciso ou sem GPS a visita sobe «contestada» e o gestor decide. Depois escolhe «Fazer pedido»
 * ou «Sem pedido» (com o motivo e a próxima visita). Sem sinal o check-in entra na fila e sobe sozinho.
 */
export function CheckinSheet({ alvo, config, escopo, onFechar, onPedido }: { alvo: AlvoCheckin | null; config: ConfigRotas | undefined; escopo: Escopo | undefined; onFechar: () => void; onPedido: (a: AlvoCheckin) => void }) {
  const toast = useToast();
  const [pos, setPos] = useState<Posicao | ErroGps | "lendo">("lendo");
  const [passo, setPasso] = useState<"checkin" | "sem_pedido">("checkin");
  const [lista, setLista] = useState<ItemChecklist[]>([]);
  const [justificativa, setJustificativa] = useState("");
  const [motivos, setMotivos] = useState<string[]>([]);
  const [proxima, setProxima] = useState("");
  const [foto, setFoto] = useState<string | null>(null);
  const [ancora, setAncora] = useState(false);
  const [enviando, setEnviando] = useState(false);
  const geracao = useRef(0);

  const ler = () => {
    const g = ++geracao.current;
    setPos("lendo");
    void lerPosicao().then((p) => g === geracao.current && setPos(p));
  };
  useEffect(() => {
    if (!alvo) return;
    setPasso("checkin");
    setJustificativa("");
    setMotivos([]);
    setProxima("");
    setFoto(null);
    setAncora(false);
    setLista((config?.checklist ?? []).map((texto) => ({ texto, feito: false })));
    ler();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- `geracao` é contador de geração (descarta leitura de GPS antiga), não ref de elemento: a limpeza precisa do valor atual
    return () => void ++geracao.current;
    // eslint-disable-next-line react-hooks/exhaustive-deps -- reinicia só ao trocar de cliente ou de rota; alvo e config chegam novos a cada render
  }, [alvo?.cliente_id, alvo?.rota_id]);

  if (!alvo || !config) return <FolhaCelular open={false} onClose={onFechar} title="Check-in">{null}</FolhaCelular>;
  const posicao = typeof pos === "object" ? pos : null;
  const av = avaliar(posicao, alvo.parada ?? null, config);
  const lendo = pos === "lendo";
  const podeDefinir = !!posicao && posicao.precisao_m <= 50 && (av.motivo === "fora_do_raio" || av.motivo === "sem_ancora");

  const registrar = async (resultado: "pedido" | "sem_pedido" | "em_andamento") => {
    if (!escopo || enviando) return;
    setEnviando(true);
    try {
      await enfileirarVisita(escopo, {
        cliente_id: alvo.cliente_id,
        cliente_nome: alvo.nome,
        rota_id: alvo.rota_id,
        pos: posicao,
        avaliacao: av,
        checklist: lista,
        // VU-30: «Fazer pedido» não é venda ainda: a visita fica em andamento até o pedido existir
        resultado: resultado === "pedido" ? "em_andamento" : resultado,
        aguarda_pedido: resultado === "pedido",
        motivo_sem_pedido: juntarMotivos(motivos),
        proxima_visita: proxima,
        justificativa,
        definir_ancora: ancora && podeDefinir,
        foto: foto ?? undefined,
      });
      toast(resultado === "pedido" ? `Check-in feito · abrindo o pedido de ${alvo.nome}` : resultado === "em_andamento" ? `Visita a ${alvo.nome} iniciada` : "Visita registrada");
      onFechar();
      if (resultado === "pedido") onPedido(alvo);
    } catch (x) {
      toast(msgErro(x, "Não foi possível salvar o check-in neste aparelho."), "erro"); // ROB-90: o texto do «aparelho não guardou» vem do erro
    } finally {
      setEnviando(false);
    }
  };

  const gps = lendo ? (
    <div className="rt-gps" role="status" data-testid="campo-checkin-gps" data-estado="lendo"><span className="rt-gps-ic"><Spinner label="Obtendo o GPS" /></span><div><b>Obtendo o GPS…</b><small>Posicione-se próximo à entrada do cliente.</small></div></div>
  ) : posicao ? (
    <div className={`rt-gps ${av.status === "normal" ? "" : "longe"}`} role="status" data-testid="campo-checkin-gps" data-estado={av.status === "normal" ? "dentro" : av.motivo}>
      <span className="rt-gps-ic">{av.status === "normal" ? <MapPin className="ic" /> : <Warning className="ic" />}</span>
      <div>
        {av.distancia_m != null ? <b>Você está a {distanciaCurta(av.distancia_m)} do cliente</b> : <b>Sem ponto do cliente no mapa</b>}
        <small>
          GPS com precisão de {Math.round(posicao.precisao_m)} m · {av.status === "normal" ? `dentro do raio de ${av.raio_m} m` : `a visita será registrada como contestada (${rotuloMotivo[av.motivo]}); o gestor decide, nada é bloqueado`}
        </small>
      </div>
    </div>
  ) : (
    <div className="rt-gps longe" role="status" data-testid="campo-checkin-gps" data-estado="sem_gps"><span className="rt-gps-ic"><Warning className="ic" /></span><div><b>Sem GPS</b><small>{ERRO_GPS[pos as ErroGps]}</small></div></div>
  );

  const rodape =
    passo === "checkin" ? (
      <>
        <button type="button" className="btn" onClick={() => setPasso("sem_pedido")} disabled={enviando} data-testid="campo-checkin-sem-pedido">Sem pedido</button>
        <button type="button" className="btn primary" onClick={() => void registrar("pedido")} disabled={enviando || lendo} data-testid="campo-checkin-pedido">Fazer pedido</button>
      </>
    ) : (
      <>
        <button type="button" className="btn" onClick={() => setPasso("checkin")} disabled={enviando}>Voltar</button>
        <button type="button" className="btn primary" onClick={() => void registrar("sem_pedido")} disabled={enviando || motivos.length === 0} data-testid="campo-checkin-registrar">Registrar visita</button>
      </>
    );

  return (
    <FolhaCelular open onClose={onFechar} title={passo === "checkin" ? `Check-in · ${alvo.nome}` : `Sem pedido · ${alvo.nome}`} footer={rodape}>
      <div className="rt-ck" data-testid="campo-checkin">
        {passo === "checkin" ? (
          <>
            {gps}
            {!lendo && (
              <button type="button" className="btn ghost rt-tentar" onClick={ler} data-testid="campo-checkin-tentar">Obter o GPS novamente</button>
            )}
            <button type="button" className="btn rt-iniciar" onClick={() => void registrar("em_andamento")} disabled={enviando || lendo} data-testid="campo-checkin-iniciar">Apenas iniciar a visita <small>(o resultado vem no check-out)</small></button>
            {podeDefinir && (
              <label className="rt-op">
                <input type="checkbox" checked={ancora} onChange={(e) => setAncora(e.target.checked)} data-testid="campo-checkin-ancora" />
                <span>Estou no cliente: usar este ponto como o endereço do cliente <small>(o gestor confere depois)</small></span>
              </label>
            )}
            {av.status === "contestada" && !lendo && (
              <div className="rt-campo">
                <label htmlFor="rt-just">Justificativa <span className="rt-opc">(opcional)</span></label>
                <textarea id="rt-just" className="in" rows={3} maxLength={500} value={justificativa} onChange={(e) => setJustificativa(e.target.value)} data-testid="campo-checkin-justificativa" />
              </div>
            )}
            {lista.length > 0 && (
              <div className="rt-campo">
                <span className="rt-lb">Na visita</span>
                <div className="rt-chk">
                  {lista.map((i, n) => (
                    <label className="rt-op" key={i.texto}>
                      <input type="checkbox" checked={i.feito} onChange={(e) => setLista((l) => l.map((x, k) => (k === n ? { ...x, feito: e.target.checked } : x)))} />
                      <span>{i.texto}</span>
                    </label>
                  ))}
                </div>
              </div>
            )}
            <div className="rt-campo">
              <span className="rt-lb">Foto da fachada <span className="rt-opc">(opcional)</span></span>
              <FotoFachada foto={foto} onMudar={setFoto} testid="campo-checkin-arquivo" />
            </div>
          </>
        ) : (
          <>
            <Motivos marcados={motivos} onMudar={setMotivos} />
            <ProximaVisita id="rt-prox" testid="campo-checkin-proxima" valor={proxima} onMudar={setProxima} />
          </>
        )}
      </div>
    </FolhaCelular>
  );
}
