/** Временные адреса привязаны к сеансу. В документ редактора попадают только оригиналы с относительными путями. */
export interface SheetImage {
  id: string;
  url: string;
  fingerprint: string;
}
export interface SheetSession {
  generation: number;
  hasDraft: boolean;
  document: string;
  originals: SheetImage[];
}

export interface SheetsApi {
  open(project: string, mode: 'open' | 'discard' | 'recover'): Promise<SheetSession>;
  import(project: string, generation: number, paths: string[]): Promise<(SheetImage & { name: string; path: string; width: number; height: number })[]>;
  save(project: string, generation: number, revision: number, document: string, draft: boolean): Promise<void>;
  export(project: string, name: string, data: string, video: boolean): Promise<string>;
}
