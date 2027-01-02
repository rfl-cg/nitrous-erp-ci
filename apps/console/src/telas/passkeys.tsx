import { useState, type FormEvent } from "react";
import { get, msgErro, post, put } from "../api";
import { dataHora } from "../format";
import type { Passkeys } from "../tipos";
import { Camada, Card, Chip, Estado, Icone, Vazio, useCarga, useToast } from "../ui";
import { criarPasskey, passkeyCancelada, temPasskey } from "../webauthn";
import { ModalMotivo } from "./motivo";

export function PasskeysTela() {
  const c = useCarga(() => get<Passkeys>("/plataforma/passkeys"), []);
  return (
    <section className="scr" aria-labelledby="h-pk">
      <div className="page-head"><div><div className="eyebrow">Método de entrada adicional; o aplicativo autenticador permanece disponível</div><h1 id="h-pk">Passkeys</h1></div></div>
      <Estado c={c} linhas={4}>{(p) => <Corpo p={p} recarregar={c.recarregar} />}</Estado>
    </section>
  );
}

const CampoCodigo = ({ valor, mudar, foco }: { valor: string; mudar: (v: string) => void; foco?: boolean }) => (
  <label className="field">Código do aplicativo autenticador
    <input className="in" inputMode="numeric" autoComplete="one-time-code" maxLength={7} value={valor} onChange={(e) => mudar(e.target.value)} data-foco={foco || undefined} />
  </label>
);

function Corpo({ p, recarregar }: { p: Passkeys; recarregar: () => void }) {
  const toast = useToast();
  const [chave, setChave] = useState(false);
  const [adicionar, setAdicionar] = useState(false);
  const [remover, setRemover] = useState<Passkeys["itens"][number] | null>(null);
  const [codigo, setCodigo] = useState("");
  const abrirChave = () => { setCodigo(""); setChave(true); };
  return (
    <div className="grid">
      <Card classe="s5" titulo="Entrada com passkey" acao={<Chip tom={p.ligada ? "ok" : ""} apagado={!p.ligada}>{p.ligada ? "Ativada" : "Desativada"}</Chip>}>
        <p className="t2" style={{ marginTop: 0 }}>
          {p.ligada
            ? "A tela de entrada oferece «Entrar com passkey». E-mail, senha e código do aplicativo (ou de recuperação) permanecem disponíveis."
            : "Desativada: a tela de entrada solicita e-mail, senha e o código do aplicativo."}
        </p>
        {!p.disponivel ? <p className="hint">Este servidor não tem o endereço do console configurado, portanto a passkey não pode ser ativada.</p> : null}
        <button className={`btn ${p.ligada ? "danger" : "primary"}`} disabled={!p.disponivel} onClick={abrirChave}>{p.ligada ? "Desativar" : "Ativar"}</button>
      </Card>
      <Card classe="s7" titulo="Minhas passkeys" sub="confirmação no aparelho com PIN, digital ou reconhecimento facial" plano
        acao={<button className="btn sm" disabled={!p.ligada || !temPasskey()} onClick={() => setAdicionar(true)}>Adicionar passkey</button>}>
        {p.itens.length === 0 ? (
          <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhuma passkey" texto={p.ligada ? "Adicione a passkey deste computador ou do celular." : "Ative a entrada com passkey para adicionar a primeira."} /></div>
        ) : (
          <ul className="list">{p.itens.map((k) => (
            <li className="li" key={k.id} style={{ alignItems: "center" }}>
              <span className="ico info"><Icone nome="key" tam={16} /></span>
              <div className="mid"><b>{k.nome}</b><span>{k.revogada_em
                ? `Revogada em ${dataHora(k.revogada_em)}: ${k.revogada_motivo === "senha" ? "a senha foi alterada" : "a verificação em duas etapas foi alterada"}. Registre novamente.`
                : `Criada em ${dataHora(k.criada_em)} · ${k.usada_em ? `usada em ${dataHora(k.usada_em)}` : "ainda não usada"}`}</span></div>
              {k.revogada_em ? <Chip tom="">Revogada</Chip> : null}
              <button className="btn sm danger" aria-label={`Remover ${k.nome}`} onClick={() => setRemover(k)}>Remover</button>
            </li>
          ))}</ul>
        )}
      </Card>

      {chave ? (
        <ModalMotivo id="m-pk-chave" titulo={p.ligada ? "Desativar a entrada com passkey" : "Ativar a entrada com passkey"} botao={p.ligada ? "Desativar" : "Ativar"} perigo={p.ligada}
          campos={p.ligada ? undefined : <CampoCodigo valor={codigo} mudar={setCodigo} />} valido={p.ligada || codigo.trim() !== ""} fechar={() => setChave(false)}
          aoConfirmar={async (motivo) => {
            await put("/plataforma/passkeys/chave", { ligada: !p.ligada, motivo, codigo: codigo.trim() });
            setChave(false);
            toast(p.ligada ? "Entrada com passkey desativada" : "Entrada com passkey ativada");
            recarregar();
          }} />
      ) : null}
      {remover ? (
        <ModalMotivo id="m-pk-remover" titulo={`Remover «${remover.nome}»`} texto="Ela não permite mais o acesso ao console. O aplicativo autenticador permanece disponível." botao="Remover" perigo fechar={() => setRemover(null)}
          aoConfirmar={async (motivo) => {
            await post(`/plataforma/passkeys/${remover.id}/apagar`, { motivo });
            setRemover(null);
            toast("Passkey removida");
            recarregar();
          }} />
      ) : null}
      {adicionar ? <Adicionar fechar={() => setAdicionar(false)} pronto={() => { setAdicionar(false); toast("Passkey adicionada"); recarregar(); }} /> : null}
    </div>
  );
}

function Adicionar({ fechar, pronto }: { fechar: () => void; pronto: () => void }) {
  const [nome, setNome] = useState("");
  const [codigo, setCodigo] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  async function enviar(e: FormEvent) {
    e.preventDefault();
    if (!nome.trim() || !codigo.trim()) return setErro("Informe o nome e o código.");
    setErro("");
    setOcupado(true);
    try {
      const d = await post<{ desafio_id: string; opcoes: Record<string, unknown> }>("/plataforma/passkeys/iniciar", { nome: nome.trim(), codigo: codigo.trim() });
      const credencial = await criarPasskey(d.opcoes);
      await post("/plataforma/passkeys", { desafio_id: d.desafio_id, credencial });
      pronto();
    } catch (x) {
      setCodigo("");
      setErro(passkeyCancelada(x) ? "A criação foi cancelada ou o tempo expirou." : x instanceof DOMException && x.name === "InvalidStateError" ? "Este aparelho já tem uma passkey registrada." : msgErro(x, "Não foi possível adicionar a passkey."));
    } finally {
      setOcupado(false);
    }
  }
  return (
    <Camada aberta guardar tipo="modal" fechar={fechar} rotuloId="m-pk-nova">
      <h2 id="m-pk-nova">Adicionar passkey</h2>
      <p>Por segurança, informe um código novo do aplicativo. Em seguida, o navegador solicita o PIN, a digital ou o reconhecimento facial.</p>
      <form onSubmit={enviar} style={{ display: "grid", gap: 10 }}>
        <label className="field">Nome<input className="in" maxLength={60} placeholder="Ex.: Celular" value={nome} onChange={(e) => setNome(e.target.value)} data-foco /></label>
        <CampoCodigo valor={codigo} mudar={setCodigo} />
        <div className="form-err" role="alert">{erro}</div>
        <div className="foot">
          <button className="btn" data-cancelar type="button" onClick={fechar}>Cancelar</button>
          <button className="btn primary" type="submit" aria-busy={ocupado} disabled={ocupado}>Continuar</button>
        </div>
      </form>
    </Camada>
  );
}
