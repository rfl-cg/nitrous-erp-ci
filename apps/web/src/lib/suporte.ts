// CD-17: acesso de suporte (só leitura) nesta aba. O token vive no sessionStorage, sem renovação. Quem decide o fim é o servidor; acabou,
// a aba fica marcada e não volta sozinha à conta de quem atende (cookie): é preciso fechá-la.
import { esvaziarSessao, gravarJson, lerJson, MARCA_SUPORTE } from "./armazenamento";

/** `fim` é o instante no relógio deste aparelho, contado a partir do que o servidor disse que resta (relógio errado não muda a conta). */
export type Suporte = { token: string; fim: number };
const ehSuporte = (v: unknown): v is Suporte => typeof v === "object" && v !== null && typeof (v as Suporte).token === "string" && typeof (v as Suporte).fim === "number";

/** A marca desta aba: com token, o acesso está aberto; sem token, já terminou. */
export const lerSuporte = (): Suporte | null => lerJson("sessao", MARCA_SUPORTE, null as Suporte | null, ehSuporte);
export const guardarSuporte = (s: Suporte) => gravarJson("sessao", MARCA_SUPORTE, s);
export function encerrarSuporteNaAba() {
  esvaziarSessao(); // o que as telas guardaram nesta aba (voltar, rascunhos) vai junto
  guardarSuporte({ token: "", fim: 0 });
}
/** Para onde a aba vai quando o acesso acaba. */
export const TELA_SUPORTE = "/suporte-entrar";
