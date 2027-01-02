import { useState } from "react";
import { get, post } from "../api";
import { data, num } from "../format";
import type { TermosConsole, VersaoDosTermos } from "../tipos";
import { Card, Chip, Estado, Vazio, useCarga, useToast } from "../ui";
import { ModalMotivo } from "./motivo";
import { Campo, ModalForm, Texto, useFocoDepois } from "./planos-form";
import "./seguranca.css";

// CD-46: versões dos termos de uso e de privacidade. O texto é escrito pelo dono; sem versão publicada o ERP não mostra nada.

const aceites = (n: number) => (n === 1 ? "1 aceite registrado" : `${num(n)} aceites registrados`);

export function TermosTela() {
  const c = useCarga(() => get<TermosConsole>("/plataforma/termos"), []);
  const [publicar, setPublicar] = useState(false);
  const [retirar, setRetirar] = useState<VersaoDosTermos | null>(null);
  const [lida, setLida] = useState("");
  const toast = useToast();
  const focar = useFocoDepois();
  const feito = (msg: string) => { setPublicar(false); setRetirar(null); toast(msg); c.recarregar(); focar("publicar-termos"); };
  const vigente = c.dados?.versoes.find((v) => !v.retirado_em)?.id;
  return (
    <section className="scr" aria-labelledby="h-termos">
      <div className="page-head"><div><div className="eyebrow">Aceite dos usuários</div><h1 id="h-termos">Termos e privacidade</h1></div></div>
      <div className="grid">
        <Card classe="s12 seg-card" titulo="Versões publicadas" sub="o aceite é individual, por usuário" plano
          acao={<button id="publicar-termos" className="btn sm primary" onClick={() => setPublicar(true)}>Publicar versão</button>}>
          <Estado c={c} linhas={3}>{(t) => t.versoes.length === 0 ? (
            <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhuma versão publicada" texto="Enquanto não houver versão publicada, o ERP não apresenta termos a nenhum usuário." /></div>
          ) : (
            <ul className="list" aria-label="Versões publicadas">{t.versoes.map((v) => (
              <li className="li seg-linha" key={v.id}>
                <div className="mid">
                  <b>Versão {v.versao}: {v.titulo}</b>
                  <span>{`Publicada em ${data(v.publicado_em)} por ${v.publicado_por} · ${aceites(v.aceites)}`}</span>
                </div>
                {v.retirado_em ? <Chip>{`Retirada em ${data(v.retirado_em)}`}</Chip> : v.id === vigente ? <Chip tom="ok">Vigente</Chip> : <Chip>Substituída</Chip>}
                <div className="seg-acoes">
                  <button className="btn sm" aria-expanded={lida === v.id} aria-label={`${lida === v.id ? "Ocultar" : "Ler"} o texto da versão ${v.versao}`} onClick={() => setLida(lida === v.id ? "" : v.id)}>{lida === v.id ? "Ocultar texto" : "Ler texto"}</button>
                  {v.retirado_em ? null : <button className="btn sm danger" aria-label={`Retirar a versão ${v.versao}`} onClick={() => setRetirar(v)}>Retirar versão</button>}
                </div>
                {lida === v.id ? <div className="seg-texto" style={{ flexBasis: "100%" }} tabIndex={0} role="region" aria-label={`Texto da versão ${v.versao}`}>{v.texto}</div> : null}
              </li>
            ))}</ul>
          )}</Estado>
        </Card>
      </div>
      {publicar ? <FormTermos fechar={() => setPublicar(false)} feito={() => feito("Versão publicada.")} /> : null}
      {retirar ? (
        <ModalMotivo id="retirar-termos" titulo="Retirar versão" botao="Retirar versão" perigo
          texto={`A versão ${retirar.versao} deixa de ser apresentada em até 20 segundos. Os aceites já registrados são mantidos. Se houver uma versão anterior não retirada, ela volta a ser a vigente.`}
          aoConfirmar={async (motivo) => { await post(`/plataforma/termos/${retirar.id}/retirar`, { motivo }); feito("Versão retirada."); }} fechar={() => setRetirar(null)} />
      ) : null}
    </section>
  );
}

function FormTermos({ fechar, feito }: { fechar: () => void; feito: () => void }) {
  const [titulo, setTitulo] = useState("");
  const [texto, setTexto] = useState("");
  return (
    <ModalForm id="form-termos" titulo="Publicar versão dos termos" botao="Publicar versão" larga fechar={fechar}
      texto="Em até 20 segundos depois da publicação, cada usuário do ERP passa a ser chamado a ler e aceitar esta versão. O uso do sistema não é bloqueado."
      enviar={async (motivo) => { await post("/plataforma/termos", { titulo, texto, motivo }); feito(); }}>
      {(erros) => (
        <>
          <Texto nome="titulo" rotulo="Título" erros={erros} valor={titulo} mudar={setTitulo} maxLength={120} inteiro data-foco />
          <Campo nome="texto" rotulo="Texto dos termos" erros={erros} inteiro>
            {(p) => <textarea className="ta" rows={10} maxLength={60000} value={texto} onChange={(e) => setTexto(e.target.value)} {...p} />}
          </Campo>
        </>
      )}
    </ModalForm>
  );
}
