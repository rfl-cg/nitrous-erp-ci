import { get } from "../api";
import { data, dataHora } from "../format";
import { Card, Chip, Estado, Vazio, useCarga, type Tom } from "../ui";

// CD-30: domínio, DNS, e-mail e certificados. O que não foi consultado aparece como «sem informação», nunca como correto.
type Situacao = "ok" | "atencao" | "ausente" | "sem_informacao";
type Dominio = {
  ativo: boolean; falta: string[]; dominio: string; verificado_em?: string;
  registros: { tipo: string; nome: string; valores: string[]; situacao: Situacao }[];
  email: { chave: string; titulo: string; situacao: Situacao; detalhe: string }[];
  registro?: { situacao: Situacao; vence_em?: string; dias?: number; detalhe: string };
  certificados: { chave: string; titulo: string; detalhe: string; vence_em?: string; dias?: number }[];
};

const SITUACAO: Record<Situacao, { rotulo: string; tom: Tom }> = {
  ok: { rotulo: "Correto", tom: "ok" },
  atencao: { rotulo: "Exige revisão", tom: "warn" },
  ausente: { rotulo: "Ausente", tom: "bad" },
  sem_informacao: { rotulo: "Sem informação", tom: "" },
};
const TIPOS: Record<string, string> = { "A/AAAA": "Endereço (A e AAAA)", NS: "Servidores de nomes (NS)", MX: "Recebimento de e-mail (MX)" };

const dias = (n: number) => (n < 0 ? "Vencido" : n === 1 ? "Falta 1 dia" : `Faltam ${n} dias`);

export function DominioTela() {
  const c = useCarga(() => get<Dominio>("/plataforma/dominio"), [], 300_000);
  return (
    <section className="scr" aria-labelledby="h-dominio">
      <div className="page-head">
        <div>
          <div className="eyebrow">{c.dados?.verificado_em ? `Conferido em ${dataHora(c.dados.verificado_em)}` : "DNS, e-mail e certificados"}</div>
          <h1 id="h-dominio">Domínio e certificados</h1>
        </div>
      </div>
      <Estado c={c} linhas={6}>{(d) => <Corpo d={d} />}</Estado>
    </section>
  );
}

function Corpo({ d }: { d: Dominio }) {
  const linha = { overflowWrap: "anywhere" } as const;
  return (
    <>
      {d.ativo ? (
        <>
          <div className="grid">
            <Card classe="s6" titulo="Proteção do e-mail do domínio" sub={d.dominio} plano>
              <ul className="list" aria-label="Proteção do e-mail do domínio">
                {d.email.map((e) => (
                  <li className="li" key={e.chave}>
                    <div className="mid" style={linha}><b>{e.titulo}</b><span>{e.detalhe}</span></div>
                    <Chip tom={SITUACAO[e.situacao].tom}>{SITUACAO[e.situacao].rotulo}</Chip>
                  </li>
                ))}
              </ul>
            </Card>
            <Card classe="s6" titulo="Registro do domínio" sub={d.dominio}>
              {d.registro?.vence_em ? (
                <dl className="kv">
                  <dt>Vencimento</dt><dd>{data(d.registro.vence_em)}</dd>
                  <dt>Prazo</dt><dd><Chip tom={(d.registro.dias ?? 0) < 30 ? "warn" : "ok"}>{dias(d.registro.dias ?? 0)}</Chip></dd>
                </dl>
              ) : <p className="note" style={linha}>{d.registro?.detalhe}</p>}
            </Card>
          </div>
          <div className="grid">
            <Card classe="s12" titulo="Registros de DNS" plano>
              <ul className="list" aria-label="Registros de DNS">
                {d.registros.map((r) => (
                  <li className="li" key={r.tipo + r.nome}>
                    <div className="mid" style={linha}>
                      <b>{TIPOS[r.tipo] ?? r.tipo} · {r.nome}</b>
                      <span className="mono">{r.valores.length ? r.valores.join(", ") : r.situacao === "ausente" ? "Nenhum registro" : "Não foi possível consultar"}</span>
                    </div>
                    <Chip tom={r.situacao === "ok" ? "ok" : ""}>{r.situacao === "ok" ? "Publicado" : SITUACAO[r.situacao].rotulo}</Chip>
                  </li>
                ))}
              </ul>
            </Card>
          </div>
        </>
      ) : (
        <div className="grid">
          <Card classe="s12" titulo="Conferência de DNS e e-mail">
            <Vazio titulo="Conferência não configurada" texto={`Nenhuma consulta de DNS ou de registro é feita. Informe ${d.falta.join(" e ")} no servidor para conferir DNS, SPF, DKIM, DMARC e o registro do domínio.`} />
          </Card>
        </div>
      )}
      <div className="grid">
        <Card classe="s6" titulo="Certificados" sub="como o público os recebe" plano>
          {d.certificados.length === 0 ? <p className="note" style={{ padding: "0 16px 14px" }}>Nenhum endereço público com certificado para conferir.</p> : (
            <ul className="list" aria-label="Certificados">
              {d.certificados.map((c) => (
                <li className="li" key={c.chave}>
                  <div className="mid" style={linha}><b>{c.titulo}</b><span>{c.vence_em ? `Válido até ${data(c.vence_em)}` : "Não foi possível ler o certificado"}</span></div>
                  {c.dias === undefined ? <Chip>Sem informação</Chip> : <Chip tom={c.dias < 0 ? "bad" : c.dias < 30 ? "warn" : "ok"}>{dias(c.dias)}</Chip>}
                </li>
              ))}
            </ul>
          )}
        </Card>
        <Card classe="s6" titulo="Bloqueios da Cloudflare">
          <Vazio titulo="Fonte não configurada" texto="Os bloqueios serão exibidos quando houver um token da Cloudflare somente de leitura." />
        </Card>
      </div>
    </>
  );
}
