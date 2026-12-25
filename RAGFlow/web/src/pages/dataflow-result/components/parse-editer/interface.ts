import { CheckedState } from '@radix-ui/react-checkbox';
import { ChunkTextMode } from '../../constant';
import { ComponentParams, IChunk } from '../../interface';

export type ArrayEditorValue = {
  key: 'json' | 'chunks';
  type: string;
  value: Record<string, unknown>[];
  params: ComponentParams;
};

export type TextEditorValue = {
  key: 'text' | 'html' | 'markdown';
  type: string;
  value: string;
  params: ComponentParams;
};

export type EditorValue = ArrayEditorValue | TextEditorValue;

export interface FormatPreserveEditorProps {
  initialValue: EditorValue;
  onSave: (value: any) => void;
  className?: string;
  isSelect?: boolean;
  isDelete?: boolean;
  isChunck?: boolean;
  handleCheckboxClick?: (id: string | number, checked: boolean) => void;
  selectedChunkIds?: string[];
  textMode?: ChunkTextMode;
  clickChunk: (chunk: IChunk) => void;
  isReadonly: boolean;
  newChunkIndex?: number;
}

export type IJsonContainerProps = {
  initialValue: ArrayEditorValue;
  isChunck?: boolean;
  handleCheck: (e: CheckedState, index: number) => void;
  selectedChunkIds: string[] | undefined;
  unescapeNewlines: (text: string) => string;
  escapeNewlines: (text: string) => string;
  onSave: (data: ArrayEditorValue) => void;
  className?: string;
  textMode?: ChunkTextMode;
  clickChunk: (chunk: IChunk) => void;
  isReadonly: boolean;
  newChunkIndex?: number;
};

export type IObjContainerProps = {
  initialValue: TextEditorValue;
  isChunck?: boolean;
  handleCheck: (e: CheckedState, index: number) => void;
  unescapeNewlines: (text: string) => string;
  escapeNewlines: (text: string) => string;
  onSave: (data: { value: string; key: string; type: string }) => void;
  className?: string;
  textMode?: ChunkTextMode;
  clickChunk: (chunk: IChunk) => void;
  isReadonly: boolean;
};
