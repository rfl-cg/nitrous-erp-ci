import { useEffect, useRef, useState, type FormEvent } from "react";
import { ApiError, get, msgErro, post, put } from "../api";
import { dataHora, diaCurto, num, relativo } from "../format";
import { Camada, Card, Chip, Estado, Grafico, Kpi, useCarga, useToast, Vazio, type Carga, type Tom } from "../ui";
import { ModalMotivo } from "./motivo";
import { copiarTexto } from "../../../web/src/lib/copiar.ts";
import type { NumeroEmpresa, NumeroNitrous, OperacaoWhatsApp, Pareamento, Pausa, Situacao, WhatsAppNumeros } from "./whatsapp.tipos";
import "./whatsapp.css";

const SIT: Record<string, { tom: Tom; texto: string }> = {
  conectado: { tom: "ok", texto: "Conectado" },
  conectando: { tom: "warn", texto: "Conectando" },
  desconectado: { tom: "bad", texto: "Desconectado" },
  desconhecido: { tom: "", texto: "Sem informação" },
};
const ESTADO_TXT: Record<string, string> = { open: "conectado", connecting: "conectando", close: "desconectado", desconhecido: "sem informação" };
const SIT_EMPRESA: Record<Situacao, { tom: Tom; texto: string }> = {
  conectado: { tom: "ok", texto: "Conectado" },
  desconectado: { tom: "bad", texto: "Desconectado" },
  sem_informacao: { tom: "", texto: "Sem informação" },
};
const PROVEDOR: Record<string, string> = { evolution: "Evolution API", simulado: "Simulado (testes)" };

const VALIDADE_QR_MS = 60_000;

const AVISO_RECONECTAR = "O número de WhatsApp da empresa está desconectado no Nitrous. Acesse Configurações › Canais de mensagem e conecte novamente.";

export function WhatsAppTela() {
  const c = useCarga(() => get<OperacaoWhatsApp>("/plataforma/whatsapp-operacao"), [], 60_000);
  const n = useCarga(() => get<WhatsAppNumeros>("/plataforma/whatsapp-numeros"), [], 60_000);
  const nitrous = useCarga(() => get<NumeroNitrous>("/plataforma/whatsapp"), [], 60_000);
  return (
    <section className="scr" aria-labelledby="h-wa">
      <div className="page-head"><div><h1 id="h-wa">WhatsApp</h1></div></div>
      <Resumo c={n} nitrous={nitrous} />
      <div className="grid">
        <CartaoNumero c={nitrous} />
        <CartaoProvedor c={n} nitrous={nitrous} />
      </div>
      <Empresas c={n} />
      <Estado c={c} linhas={6}>{(w) => <Corpo w={w} />}</Estado>
    </section>
  );
}

// ---------- números das empresas ----------

function Resumo({ c, nitrous }: { c: Carga<WhatsAppNumeros>; nitrous: Carga<NumeroNitrous> }) {
  if (!c.dados) return null; // o erro e a espera aparecem no cartão das empresas
  const d = c.dados;
  const p = nitrous.dados;
  // o número do Nitrous entra na conta quando há provedor; sem resposta do servidor ele fica «sem informação»
  const doNitrous: Situacao | null = !p ? "sem_informacao" : !p.disponivel ? null : p.situacao === "conectado" ? "conectado" : p.situacao === "indisponivel" ? "sem_informacao" : "desconectado";
  const todos = [...d.empresas.map((e) => e.situacao), ...(doNitrous ? [doNitrous] : [])];
  const ligados = todos.filter((s) => s === "conectado").length;
  const sem = todos.filter((s) => s === "sem_informacao").length;
  return (
    <div className="grid kpis">
      <Kpi rotulo="Números conectados" valor={todos.length ? `${num(ligados)} de ${num(todos.length)}` : "—"}
        sub={todos.length === 0 ? "Nenhum número com canal ativado" : sem ? `${num(sem)} sem informação` : "Nitrous e empresas"} />
      <Kpi rotulo="Mensagens das empresas hoje" valor={num(d.enviadas_hoje)} sub="enviadas por WhatsApp" />
      <Kpi rotulo="Mensagens na fila" valor={num(d.na_fila)} sub={d.pausa.pausado ? "envios pausados" : "aguardando envio"} />
      <Kpi rotulo="Falhas das empresas hoje" valor={num(d.falhas_hoje)} sub="envios encerrados sem sucesso" />
    </div>
  );
}

function Empresas({ c }: { c: Carga<WhatsAppNumeros> }) {
  const toast = useToast();
  const [copiar, setCopiar] = useState(false);
  async function copiarAviso(e: NumeroEmpresa) {
    const ok = await copiarTexto(AVISO_RECONECTAR);
    setCopiar(!ok);
    if (ok) toast(`Aviso copiado para enviar a ${e.empresa}.`);
  }
  return (
    <>
      <div className="grid">
        <Card classe="s12" titulo="Números das empresas" sub="sem telefones nem conteúdo" plano>
          <Estado c={c} linhas={4}>
            {(d) => d.empresas.length === 0 ? (
              <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum número de empresa" texto="Nenhuma empresa tem o canal de WhatsApp ativado." /></div>
            ) : (
              <div className="tw stack"><table className="tbl-cards">
                <thead><tr><th>Empresa</th><th>Situação</th><th>Desde</th><th>Enviadas hoje</th><th>Falhas hoje</th><th aria-label="Ações"></th></tr></thead>
                <tbody>{d.empresas.map((e, i) => (
                  <tr key={`${e.empresa}-${i}`}>
                    <td><b>{e.empresa}</b></td>
                    <td data-l="Situação"><Chip tom={SIT_EMPRESA[e.situacao].tom}>{SIT_EMPRESA[e.situacao].texto}</Chip></td>
                    <td data-l="Desde">{e.desde ? dataHora(e.desde) : "Não informado"}</td>
                    <td data-l="Enviadas hoje" className="num">{num(e.enviadas_hoje)}</td>
                    <td data-l="Falhas hoje" className="num">{num(e.falhas_hoje)}</td>
                    <td>{e.situacao === "desconectado" ? <button className="btn sm" aria-label={`Copiar aviso para ${e.empresa}`} onClick={() => copiarAviso(e)}>Copiar aviso</button> : null}</td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </Estado>
          {copiar ? (
            <div className="wa-copia">
              <label className="field">Não foi possível copiar automaticamente. Selecione e copie o texto do aviso.
                <textarea className="ta" readOnly value={AVISO_RECONECTAR} onFocus={(e) => e.target.select()} autoFocus />
              </label>
            </div>
          ) : null}
        </Card>
      </div>
      {c.dados ? <EnviosPorDia d={c.dados} /> : null}
    </>
  );
}

function EnviosPorDia({ d }: { d: WhatsAppNumeros }) {
  const rot = d.dias.map((x) => diaCurto(x.dia));
  return (
    <div className="grid">
      <Card classe="s12" titulo="Envios das empresas por dia" sub="14 dias · entregas e falhas">
        <div className="legend"><span><i style={{ background: "var(--c1)" }} />Entregues</span><span><i style={{ background: "var(--c4)" }} />Enviadas sem confirmação de entrega</span><span><i style={{ background: "var(--danger)" }} />Falhas</span></div>
        <Grafico tipo="stack" altura={200} rotulos={rot} series={[
          { nome: "Entregues", cor: "--c1", v: d.dias.map((x) => x.entregues) },
          { nome: "Enviadas sem confirmação de entrega", cor: "--c4", v: d.dias.map((x) => x.sem_confirmacao) },
          { nome: "Falhas", cor: "--danger", v: d.dias.map((x) => x.falhas) },
        ]} />
        <details className="wa-tabela-dias">
          <summary>Ver em tabela</summary>
          <div className="tw"><table>
            <thead><tr><th>Dia</th><th>Entregues</th><th>Sem confirmação</th><th>Falhas</th></tr></thead>
            <tbody>{d.dias.map((x) => (
              <tr key={x.dia}><td>{diaCurto(x.dia)}</td><td className="num">{num(x.entregues)}</td><td className="num">{num(x.sem_confirmacao)}</td><td className="num">{num(x.falhas)}</td></tr>
            ))}</tbody>
          </table></div>
        </details>
      </Card>
    </div>
  );
}

// ---------- número do Nitrous ----------

function CartaoNumero({ c }: { c: Carga<NumeroNitrous> }) {
  return (
    <Card classe="s6" titulo="Conectar o número do Nitrous" sub="códigos de verificação">
      <Estado c={c} linhas={3}>{(p) => <Numero p={p} recarregar={c.recarregar} />}</Estado>
    </Card>
  );
}

function Numero({ p, recarregar }: { p: NumeroNitrous; recarregar: () => void }) {
  const toast = useToast();
  const [acao, setAcao] = useState<"conectar" | "desconectar" | null>(null);
  const [qr, setQr] = useState<Pareamento | null>(null);
  const [vivo, setVivo] = useState<NumeroNitrous | null>(null);
  const atual = vivo ?? p;
  const [expirado, setExpirado] = useState(false);
  const recarregarRef = useRef(recarregar);
  recarregarRef.current = recarregar;
  // uma carga nova do servidor vale mais que a última consulta da espera; conectado, o QR deixa de valer
  useEffect(() => {
    setVivo(null);
    if (p.situacao === "conectado") { setQr(null); setExpirado(false); }
  }, [p]);
  // o QR vale por pouco tempo: depois disso sai da tela, para ninguém tentar ler um código vencido
  useEffect(() => {
    if (!qr) return;
    const t = setTimeout(() => { setQr(null); setExpirado(true); }, VALIDADE_QR_MS);
    return () => clearTimeout(t);
  }, [qr]);
  const aguardando = qr !== null && atual.situacao !== "conectado";
  // pergunta o estado a cada 3 s só enquanto o QR está na tela e a aba visível
  useEffect(() => {
    if (!aguardando) return;
    let fim = false;
    const t = setInterval(() => {
      if (document.visibilityState !== "visible") return;
      get<NumeroNitrous>("/plataforma/whatsapp").then(
        (s) => {
          if (fim) return;
          if (s.situacao !== "conectado") return setVivo(s);
          setQr(null);
          setExpirado(false);
          toast("Número conectado.");
          recarregarRef.current();
        },
        () => {}, // falha passageira: a próxima consulta tenta de novo
      );
    }, 3000);
    return () => { fim = true; clearInterval(t); };
  }, [aguardando, toast]);

  if (!atual.disponivel) return <p className="note">O provedor de WhatsApp não está configurado neste servidor. Os códigos de verificação seguem por e-mail.</p>;
  const sit = atual.situacao === "indisponivel" ? SIT.desconhecido : SIT[atual.situacao === "ausente" ? "desconectado" : atual.situacao];
  return (
    <>
      <p><Chip tom={sit.tom}>{sit.texto}</Chip></p>
      {atual.situacao === "indisponivel" ? <p className="note" style={{ marginTop: 8 }}>O servidor de WhatsApp não respondeu agora.</p> : null}
      {atual.situacao !== "conectado" && atual.situacao !== "indisponivel" ? (
        <p className="note" style={{ marginTop: 8 }}>Para conectar, informe a sua senha e o código do autenticador e leia o QR Code com o celular do número do Nitrous.</p>
      ) : null}
      {qr && atual.situacao !== "conectado" ? (
        <div className="wa-qr">
          {qr.imagem ? <img src={qr.imagem} width={200} height={200} alt="QR Code para conectar o número do Nitrous" /> : <p className="note">O servidor não enviou o QR Code. Gere um novo.</p>}
          <ol>
            <li>No celular, abra o WhatsApp.</li>
            <li>Acesse «Aparelhos conectados» e toque em «Conectar um aparelho».</li>
            <li>Aponte a câmera para o QR Code.</li>
            {qr.codigo ? <li>Sem a câmera, toque em «Conectar com número de telefone» e informe o código <b className="mono">{qr.codigo}</b>.</li> : null}
          </ol>
          <p className="note">O QR Code expira em 1 minuto.</p>
        </div>
      ) : null}
      {expirado && !qr && atual.situacao !== "conectado" ? <p className="note" role="status" style={{ marginTop: 8 }}>O QR Code expirou. Gere um novo para conectar.</p> : null}
      <div className="wa-acoes">
        {atual.situacao === "indisponivel" ? <button className="btn" onClick={() => { setVivo(null); recarregar(); }}>Tentar novamente</button> : null}
        {atual.situacao === "conectado" ? (
          <button className="btn danger" onClick={() => setAcao("desconectar")}>Desconectar número</button>
        ) : atual.situacao !== "indisponivel" ? (
          <button className="btn primary" onClick={() => setAcao("conectar")}>{qr || expirado ? "Gerar novo QR Code" : "Conectar número"}</button>
        ) : null}
      </div>
      {acao ? (
        <Identidade
          acao={acao}
          fechar={() => setAcao(null)}
          aoConectar={(r) => {
            setAcao(null);
            setExpirado(false);
            if (r.situacao === "conectado") {
              toast("Número conectado.");
              recarregar();
            } else setQr(r);
          }}
          aoDesconectar={() => {
            setAcao(null);
            setQr(null);
            setExpirado(false);
            toast("Número desconectado.");
            recarregar();
          }}
        />
      ) : null}
    </>
  );
}

/** Confirmação de identidade exigida pelo servidor para conectar ou desconectar o número. */
function Identidade({ acao, fechar, aoConectar, aoDesconectar }: { acao: "conectar" | "desconectar"; fechar: () => void; aoConectar: (r: Pareamento) => void; aoDesconectar: () => void }) {
  const [senha, setSenha] = useState("");
  const [codigo, setCodigo] = useState("");
  const [erros, setErros] = useState<{ senha_atual?: string; codigo?: string; geral?: string }>({});
  const [ocupado, setOcupado] = useState(false);
  const campoSenha = useRef<HTMLInputElement>(null);
  const campoCodigo = useRef<HTMLInputElement>(null);
  const focar = (e: { senha_atual?: string; codigo?: string }) => {
    if (e.senha_atual) campoSenha.current?.focus();
    else if (e.codigo) campoCodigo.current?.focus();
  };
  async function enviar(ev: FormEvent) {
    ev.preventDefault();
    if (ocupado) return;
    const falta = { senha_atual: senha ? undefined : "Informe a sua senha.", codigo: codigo.trim() ? undefined : "Informe o código do autenticador." };
    setErros(falta);
    if (falta.senha_atual || falta.codigo) return focar(falta);
    setOcupado(true);
    const corpo = { senha_atual: senha, codigo: codigo.trim() };
    try {
      if (acao === "conectar") aoConectar(await post<Pareamento>("/plataforma/whatsapp/conectar", corpo));
      else {
        await post("/plataforma/whatsapp/desconectar", corpo);
        aoDesconectar();
      }
    } catch (e) {
      const campos = e instanceof ApiError ? e.fields : {};
      const novos = { senha_atual: campos.senha_atual, codigo: campos.codigo, geral: campos.senha_atual || campos.codigo ? undefined : msgErro(e, "Não foi possível concluir.") };
      setErros(novos);
      focar(novos);
      setOcupado(false);
    }
  }
  const titulo = acao === "conectar" ? "Conectar o número do Nitrous" : "Desconectar o número do Nitrous";
  return (
    <Camada aberta guardar tipo="modal" fechar={fechar} rotuloId="h-wa-id">
      <h2 id="h-wa-id">{titulo}</h2>
      <p>{acao === "conectar" ? "Confirme a sua identidade para gerar o QR Code." : "Os códigos de verificação passam a ser enviados por e-mail até o número ser conectado novamente."}</p>
      <form onSubmit={enviar} noValidate style={{ display: "grid", gap: 10 }}>
        <label className="field" htmlFor="wa-senha">Sua senha
          <input ref={campoSenha} id="wa-senha" data-foco className="in" type="password" autoComplete="current-password" value={senha} onChange={(e) => setSenha(e.target.value)} aria-invalid={!!erros.senha_atual} aria-describedby={erros.senha_atual ? "wa-senha-erro" : undefined} />
        </label>
        {erros.senha_atual ? <div id="wa-senha-erro" className="form-err">{erros.senha_atual}</div> : null}
        <label className="field" htmlFor="wa-codigo">Código do autenticador
          <input ref={campoCodigo} id="wa-codigo" className="in" inputMode="numeric" autoComplete="one-time-code" maxLength={12} value={codigo} onChange={(e) => setCodigo(e.target.value)} aria-invalid={!!erros.codigo} aria-describedby={erros.codigo ? "wa-codigo-erro" : undefined} />
        </label>
        {erros.codigo ? <div id="wa-codigo-erro" className="form-err">{erros.codigo}</div> : null}
        {erros.geral ? <div className="form-err" role="alert">{erros.geral}</div> : null}
        <div className="foot">
          <button type="button" className="btn" data-cancelar onClick={fechar}>Cancelar</button>
          <button type="submit" className={`btn ${acao === "conectar" ? "primary" : "danger"}`} disabled={ocupado} aria-busy={ocupado}>{acao === "conectar" ? "Gerar QR Code" : "Desconectar número"}</button>
        </div>
      </form>
    </Camada>
  );
}

// ---------- provedor, limites e pausa ----------

const TEXTO_PAUSAR = "As mensagens de WhatsApp das empresas deixam de ser enviadas e aguardam na fila até a retomada. O link de aprovação por WhatsApp é recusado, e os avisos com prazo vencido são encerrados sem envio. Na retomada, respostas fora do prazo de 24 h e lembretes de cobrança de contas pagas, canceladas ou alteradas são encerrados sem envio.";
const TEXTO_RETOMAR = "As mensagens retidas são enviadas como foram criadas, inclusive avisos antigos, dentro dos limites de cada canal. São encerradas sem envio: respostas fora do prazo de 24 h (no WhatsApp oficial, também os demais textos sem modelo aprovado), avisos com prazo vencido ou sobre assunto já resolvido, mensagens de canal desativado ou a contatos sem autorização para recebê-las e lembretes de cobrança de contas pagas, canceladas ou alteradas.";

function CartaoProvedor({ c, nitrous }: { c: Carga<WhatsAppNumeros>; nitrous: Carga<NumeroNitrous> }) {
  const toast = useToast();
  // a pausa como estava quando a confirmação abriu: a carga de 60 s não pode trocar a ação do diálogo aberto
  const [confirmar, setConfirmar] = useState<Pausa | null>(null);
  const [conflito, setConflito] = useState(false);
  const p = nitrous.dados;
  return (
    <Card classe="s6" titulo="Provedor e limites">
      <Estado c={c} linhas={5}>
        {(d) => (
          <>
            <dl className="kv">
              <dt>Provedor do número do Nitrous</dt><dd>{!p ? "Não informado" : !p.disponivel ? "Não configurado" : PROVEDOR[p.provedor] ?? p.provedor}</dd>
              <dt>Envio das mensagens das empresas</dt><dd>{d.envio_real ? "Envio real ativado" : "Envio real desativado no servidor"}</dd>
              <dt>Mensagens por minuto</dt><dd>{num(d.limites.por_minuto)}</dd>
              <dt>Mensagens em 24 horas</dt><dd>{num(d.limites.por_dia)}</dd>
              <dt>Mensagens por contato em 24 horas</dt><dd>{num(d.limites.por_contato_dia)}</dd>
              <dt>Teto de números de empresas</dt><dd>{num(d.limites.teto_numeros)}</dd>
            </dl>
            <p className="hint">Os três primeiros limites são os iniciais de cada canal; a empresa pode alterar os seus.</p>
            <div className="wa-pausa">
              <span id="wa-pausa-nome">Pausar envios automáticos</span>
              <button className="sw" role="switch" aria-checked={d.pausa.pausado} aria-labelledby="wa-pausa-nome" aria-describedby="wa-pausa-dica" onClick={() => { setConflito(false); setConfirmar(d.pausa); }} />
            </div>
            <p className="hint" id="wa-pausa-dica">Retém na fila as mensagens de WhatsApp de todas as empresas, inclusive as respostas escritas na caixa de conversas. O link de aprovação por WhatsApp é recusado durante a pausa. Os códigos de verificação do número do Nitrous continuam sendo enviados. Aviso com prazo vencido é encerrado.</p>
            {d.pausa.pausado ? <p className="wa-aviso" role="status">Envios pausados{d.pausa.desde ? ` desde ${dataHora(d.pausa.desde)}` : ""}.</p> : null}
            {conflito ? <p className="form-err" role="alert">A pausa foi alterada em outra sessão. Nenhuma alteração foi aplicada. Confira a situação atual.</p> : null}
          </>
        )}
      </Estado>
      {confirmar ? (
        <ModalMotivo
          id="h-wa-pausa"
          titulo={confirmar.pausado ? "Retomar envios automáticos" : "Pausar envios automáticos"}
          texto={confirmar.pausado ? TEXTO_RETOMAR : TEXTO_PAUSAR}
          botao={confirmar.pausado ? "Retomar envios" : "Pausar envios"}
          perigo={!confirmar.pausado}
          fechar={() => setConfirmar(null)}
          aoConfirmar={async (motivo) => {
            try {
              await put("/plataforma/whatsapp-pausa", { pausado: !confirmar.pausado, versao: confirmar.versao, motivo });
            } catch (e) {
              if (!(e instanceof ApiError && e.status === 409)) throw e;
              setConfirmar(null);
              setConflito(true);
              c.recarregar();
              return;
            }
            setConfirmar(null);
            toast(confirmar.pausado ? "Envios retomados." : "Envios pausados.");
            c.recarregar();
          }}
        />
      ) : null}
    </Card>
  );
}

// ---------- consumo do número do Nitrous (WA-03) ----------

function Corpo({ w }: { w: OperacaoWhatsApp }) {
  const p = w.plataforma;
  const sit = SIT[p.situacao] ?? SIT.desconhecido;
  const t = w.total_periodo;
  const rot = w.dias.map((d) => diaCurto(d.dia));
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Estado do número" valor={<Chip tom={sit.tom}>{sit.texto}</Chip>} sub={p.desde ? `${p.em_queda ? "caiu " : "desde "}${relativo(p.desde)} · instância ${p.instancia}` : `instância ${p.instancia} · nenhum evento recebido ainda`} />
        <Kpi rotulo="Códigos enviados hoje" valor={num(w.hoje.codigos_whatsapp + w.hoje.codigos_email)} sub={`${num(w.hoje.codigos_whatsapp)} por WhatsApp · ${num(w.hoje.codigos_email)} por e-mail`} />
        <Kpi rotulo="Falhas de envio hoje" valor={num(w.hoje.falhas)} sub={`${num(t.falhas)} em 14 dias`} />
        <Kpi rotulo="Mensagens recebidas hoje" valor={num(w.hoje.recebidas)} sub={`${num(w.hoje.respondidas)} respondidas pelo Assistente`} />
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Mensagens por dia" sub="14 dias · Assistente do WhatsApp">
          <div className="legend"><span><i style={{ background: "var(--c1)" }} />Recebidas</span><span><i style={{ background: "var(--c3)" }} />Respondidas</span></div>
          <Grafico tipo="bar" altura={190} rotulos={rot} series={[{ nome: "Recebidas", cor: "--c1", v: w.dias.map((d) => d.recebidas) }, { nome: "Respondidas", cor: "--c3", v: w.dias.map((d) => d.respondidas) }]} />
        </Card>
        <Card classe="s5" titulo="Códigos por dia" sub="14 dias · enviados e falhas">
          <div className="legend"><span><i style={{ background: "var(--c1)" }} />WhatsApp</span><span><i style={{ background: "var(--c3)" }} />E-mail</span><span><i style={{ background: "var(--danger)" }} />Falhas</span></div>
          <Grafico tipo="stack" altura={190} rotulos={rot} series={[
            { nome: "WhatsApp", cor: "--c1", v: w.dias.map((d) => d.codigos_whatsapp) },
            { nome: "E-mail", cor: "--c3", v: w.dias.map((d) => d.codigos_email) },
            { nome: "Falhas", cor: "--danger", v: w.dias.map((d) => d.falhas) },
          ]} />
        </Card>
      </div>
      <div className="grid">
        <Card classe="s4" titulo="Códigos por finalidade" sub="14 dias">
          <dl className="kv">
            <dt>Recuperar a senha</dt><dd>{num(t.recuperacao)}</dd>
            <dt>Segundo fator (entrada)</dt><dd>{num(t.segundo_fator)}</dd>
            <dt>Confirmar o celular</dt><dd>{num(t.confirmacao)}</dd>
            <dt>Falhas</dt><dd>{num(t.falhas)}</dd>
          </dl>
          <p className="hint">Falha no WhatsApp: o mesmo código é enviado por e-mail. Os registros de envio são excluídos após {w.retencao_dias > 0 ? `${w.retencao_dias} dias` : "—  (expurgo desativado)"}.</p>
        </Card>
        <Card classe="s4" titulo="Assistente do WhatsApp" sub="14 dias">
          <dl className="kv">
            <dt>Recebidas</dt><dd>{num(t.recebidas)}</dd>
            <dt>Respondidas</dt><dd>{num(t.respondidas)}</dd>
            <dt>Com erro</dt><dd>{num(t.erros_assistente)}</dd>
          </dl>
          <p className="hint">Contagem das mensagens processadas de todas as empresas; o conteúdo não é armazenado.</p>
        </Card>
        <Card classe="s4" titulo="Últimas alterações de estado">
          {w.transicoes.length === 0 ? <p className="note">Nenhuma alteração registrada.</p> : (
            <ul className="list">{w.transicoes.map((x, i) => (
              <li className="li" key={i}><div className="mid"><b>{x.nome}: {ESTADO_TXT[x.de] ?? x.de} → {ESTADO_TXT[x.para] ?? x.para}</b><span>{dataHora(x.em)}</span></div></li>
            ))}</ul>
          )}
        </Card>
      </div>
    </>
  );
}
