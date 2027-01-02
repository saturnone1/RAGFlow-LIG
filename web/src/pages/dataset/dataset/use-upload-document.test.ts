/*
 *  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
 *
 *  Licensed under the Apache License, Version 2.0 (the "License");
 *  you may not use this file except in compliance with the License.
 *  You may obtain a copy of the License at
 *
 *      http://www.apache.org/licenses/LICENSE-2.0
 *
 *  Unless required by applicable law or agreed to in writing, software
 *  distributed under the License is distributed on an "AS IS" BASIS,
 *  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 *  See the License for the specific language governing permissions and
 *  limitations under the License.
 */

import { act, renderHook, waitFor } from '@testing-library/react';

// NOTE: this suite uses jest.mock, so it is transformed by esbuild-jest's
// babel pipeline, which does not strip TypeScript. Imported bindings must not
// appear in type annotations, so shapes are declared locally and values are
// cast at the call site.
type Doc = {
  id: string;
  name: string;
  parser_config?: Record<string, unknown>;
  [key: string]: unknown;
};

const mockUpload = jest.fn();
const mockRun = jest.fn();
const mockWarning = jest.fn();
const mockFetchQuery = jest.fn();

// Per-test gap fixtures: pre-upload gaps by file name, and post-upload
// document gaps keyed by document name. The real gap detection is covered by
// utils.test.ts; here both validators are stubbed so the wiring under test is
// which documents the hook auto-parses.
let mockUploadGaps: Array<Record<string, unknown>> = [];
let mockDocumentGaps: Record<string, Array<Record<string, unknown>>> = {};
// The warning mock auto-confirms by default so the pre-existing gap tests
// keep flowing into the upload; cancellation tests flip this off.
let mockAutoConfirmWarning = true;
let mockIdentity = 'Bearer public-alice-session';
jest.mock('@/utils/authorization-util', () => ({
  getAuthorization: () => mockIdentity,
}));

// The pipeline-missing check runs imperatively at submit time through
// queryClient.fetchQuery, so the suite stubs the client plus the query
// options factory instead of rendering a provider.
jest.mock('@/hooks/use-agent-request', () => ({
  canvasVersionListQuery: (canvasId: string) => ({
    queryKey: ['canvasVersionList', canvasId],
  }),
}));

jest.mock('@tanstack/react-query', () => ({
  useQueryClient: () => ({ fetchQuery: mockFetchQuery }),
}));

jest.mock('@/hooks/use-document-request', () => ({
  useUploadDocument: () => ({ uploadDocument: mockUpload, loading: false }),
  useRunDocument: () => ({ runDocumentByIds: mockRun, loading: false }),
}));

jest.mock('./use-parser-gap-validation', () => ({
  useParserGapValidation: () => ({
    findParseGaps: (names: string[]) =>
      mockUploadGaps.filter((gap) => names.includes(gap.name as string)),
    findDocumentParseGaps: (docs: Doc[]) =>
      docs.flatMap((doc) => mockDocumentGaps[doc.name] ?? []),
  }),
}));

jest.mock('@/components/ui/modal/modal', () => ({
  Modal: {
    warning: (options: { onOk?: () => void }) => {
      mockWarning(options);
      if (mockAutoConfirmWarning) {
        options.onOk?.();
      }
    },
  },
}));

jest.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

import { useHandleUploadDocument } from './use-upload-document';

function makeDoc(overrides: Partial<Doc> = {}): Doc {
  return { id: 'doc-1', name: 'photo.jpg', parser_config: {}, ...overrides };
}

function uploadOkResponse(docs: Doc[]) {
  return { code: 0, data: docs };
}

beforeEach(() => {
  mockIdentity = 'Bearer public-alice-session';
  jest.clearAllMocks();
  mockUploadGaps = [];
  mockDocumentGaps = {};
  mockAutoConfirmWarning = true;
  mockUpload.mockResolvedValue(uploadOkResponse([makeDoc()]));
  // Default to a live pipeline: the version list resolves non-empty.
  mockFetchQuery.mockResolvedValue([{ id: 'version-1' }]);
});

it('holds encrypted PDFs until saved, while parsing ordinary uploads immediately', async () => {
  mockUpload.mockResolvedValue(
    uploadOkResponse([
      makeDoc({ id: 'plain', name: 'plain.pdf', pdf_status: 'readable' }),
      makeDoc({
        id: 'locked-a',
        name: 'a.pdf',
        pdf_status: 'password_required',
      }),
      makeDoc({
        id: 'locked-b',
        name: 'b.pdf',
        pdf_status: 'password_required',
      }),
    ]),
  );
  const { result } = renderHook(() => useHandleUploadDocument());
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: true,
    });
  });
  expect(mockRun).toHaveBeenCalledWith({ documentIds: ['plain'], run: 1 });
  expect(result.current.passwordDocument?.id).toBe('locked-a');
  expect(result.current.passwordParseOnSave).toBe(true);
  act(() => {
    result.current.completePassword();
    result.current.completePassword();
  });
  expect(mockRun).toHaveBeenCalledTimes(2);
  expect(mockRun).toHaveBeenLastCalledWith({
    documentIds: ['locked-a'],
    run: 1,
  });
  expect(result.current.passwordDocument?.id).toBe('locked-b');
  act(() => {
    result.current.skipPassword();
  });
  expect(result.current.passwordDocument).toBeUndefined();
  expect(mockRun).toHaveBeenCalledTimes(2);
});

it('collects passwords without parsing when parse-on-creation is off', async () => {
  mockUpload.mockResolvedValue(
    uploadOkResponse([
      makeDoc({ id: 'locked', pdf_status: 'password_required' }),
    ]),
  );
  const { result } = renderHook(() => useHandleUploadDocument());
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: false,
    });
  });
  act(() => {
    result.current.completePassword();
  });
  expect(mockRun).not.toHaveBeenCalled();
  expect(result.current.passwordDocument).toBeUndefined();
});

it('keeps a completely failed upload dialog open instead of pretending partial success', async () => {
  mockUpload.mockResolvedValue({
    code: 500,
    data: [],
    message: 'Upload failed',
  });
  const { result } = renderHook(() => useHandleUploadDocument());
  act(() => {
    result.current.showDocumentUploadModal();
  });
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: true,
    });
  });
  expect(result.current.documentUploadVisible).toBe(true);
  expect(result.current.passwordDocument).toBeUndefined();
  expect(mockRun).not.toHaveBeenCalled();
});

it('retains the password prompt for successful PDFs in a partial upload', async () => {
  mockUpload.mockResolvedValue({
    code: 500,
    message: 'another file failed',
    data: [makeDoc({ id: 'locked', pdf_status: 'password_required' })],
  });
  const { result } = renderHook(() => useHandleUploadDocument());
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf'), new File(['x'], 'b.bad')],
      parseOnCreation: true,
    });
  });
  expect(result.current.passwordDocument?.id).toBe('locked');
  expect(mockRun).not.toHaveBeenCalled();
});

it('does not parse or show password details from an upload completed after an account switch', async () => {
  let finish!: (value: unknown) => void;
  mockUpload.mockReturnValue(
    new Promise((resolve) => {
      finish = resolve;
    }),
  );
  const { result } = renderHook(() => useHandleUploadDocument());
  let upload!: Promise<unknown>;
  act(() => {
    upload = result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: true,
    });
  });
  mockIdentity = 'Bearer public-bob-session';
  await act(async () => {
    finish(
      uploadOkResponse([
        makeDoc({ id: 'old-owner', pdf_status: 'password_required' }),
      ]),
    );
    await upload;
  });
  expect(result.current.passwordDocument).toBeUndefined();
  expect(mockRun).not.toHaveBeenCalled();
});

it('clears password work when navigating to another dataset and fences old callbacks', async () => {
  mockUpload.mockResolvedValue(
    uploadOkResponse([
      makeDoc({ id: 'locked', pdf_status: 'password_required' }),
    ]),
  );
  const { result, rerender } = renderHook(
    ({ id }) => useHandleUploadDocument(undefined, id),
    { initialProps: { id: 'dataset-a' } },
  );
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: true,
    });
  });
  const oldComplete = result.current.completePassword;
  rerender({ id: 'dataset-b' });
  act(() => {
    oldComplete();
  });
  expect(result.current.passwordDocument).toBeUndefined();
  expect(mockRun).not.toHaveBeenCalled();
});

// The regression case for the auto-parse bug: an unsupported file type (here
// a presentation) is reseeded by the backend with its dedicated pipeline, and
// the uploaded response carries the converted parser_config. The pre-upload gap
// prediction must not exclude the document from auto-parse anymore —
// runnability follows the document's actual config.
it('auto-parses a document the backend switched to a dedicated parser', async () => {
  mockUploadGaps = [
    { reason: 'unsupportedType', name: 'deck.pptx', fileType: 'PowerPoint' },
  ];
  mockUpload.mockResolvedValue(
    uploadOkResponse([
      makeDoc({
        id: 'doc-deck',
        name: 'deck.pptx',
        parser_config: {
          'Parser:parse': { setups: [{ fileFormat: 'slides' }] },
        },
      }),
    ]),
  );

  const { result } = renderHook(() => useHandleUploadDocument());
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'deck.pptx')],
      parseOnCreation: true,
    });
  });

  expect(mockWarning).toHaveBeenCalledTimes(1);
  await waitFor(() => expect(mockRun).toHaveBeenCalledTimes(1));
  expect(mockRun).toHaveBeenCalledWith({
    documentIds: ['doc-deck'],
    run: 1,
  });
});

it('skips auto-parse when the uploaded config still has a gap', async () => {
  mockUploadGaps = [
    { reason: 'missingModel', name: 'song.mp3', fileType: 'Audio' },
  ];
  mockUpload.mockResolvedValue(
    uploadOkResponse([makeDoc({ id: 'doc-audio', name: 'song.mp3' })]),
  );
  mockDocumentGaps = {
    'song.mp3': [
      { reason: 'missingModel', name: 'song.mp3', fileType: 'Audio' },
    ],
  };

  const { result } = renderHook(() => useHandleUploadDocument());
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'song.mp3')],
      parseOnCreation: true,
    });
  });

  await waitFor(() => expect(mockUpload).toHaveBeenCalledTimes(1));
  // Give the floating proceedUpload promise a chance to settle before
  // asserting it did not schedule a run.
  await act(async () => {
    await Promise.resolve();
  });
  expect(mockRun).not.toHaveBeenCalled();
});

it('auto-parses only the runnable documents of a mixed batch', async () => {
  mockUpload.mockResolvedValue(
    uploadOkResponse([
      makeDoc({ id: 'doc-pdf', name: 'a.pdf' }),
      makeDoc({ id: 'doc-audio', name: 'song.mp3' }),
    ]),
  );
  mockDocumentGaps = {
    'song.mp3': [
      { reason: 'missingModel', name: 'song.mp3', fileType: 'Audio' },
    ],
  };

  const { result } = renderHook(() => useHandleUploadDocument());
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf'), new File(['x'], 'song.mp3')],
      parseOnCreation: true,
    });
  });

  await waitFor(() => expect(mockRun).toHaveBeenCalledTimes(1));
  expect(mockRun).toHaveBeenCalledWith({
    documentIds: ['doc-pdf'],
    run: 1,
  });
});

it('does not run when auto-parse is unchecked', async () => {
  const { result } = renderHook(() => useHandleUploadDocument());
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: false,
    });
  });

  await waitFor(() => expect(mockUpload).toHaveBeenCalledTimes(1));
  await act(async () => {
    await Promise.resolve();
  });
  expect(mockRun).not.toHaveBeenCalled();
});

it('does not run when the upload fails', async () => {
  mockUpload.mockResolvedValue({ code: 123, message: 'boom' });

  const { result } = renderHook(() => useHandleUploadDocument());
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: true,
    });
  });

  await waitFor(() => expect(mockUpload).toHaveBeenCalledTimes(1));
  await act(async () => {
    await Promise.resolve();
  });
  expect(mockRun).not.toHaveBeenCalled();
});

it('auto-parses every document on the no-gap path without a warning modal', async () => {
  mockUpload.mockResolvedValue(
    uploadOkResponse([
      makeDoc({ id: 'doc-a', name: 'a.pdf' }),
      makeDoc({ id: 'doc-b', name: 'b.docx' }),
    ]),
  );

  const { result } = renderHook(() => useHandleUploadDocument());
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf'), new File(['x'], 'b.docx')],
      parseOnCreation: true,
    });
  });

  expect(mockWarning).not.toHaveBeenCalled();
  await waitFor(() => expect(mockRun).toHaveBeenCalledTimes(1));
  expect(mockRun).toHaveBeenCalledWith({
    documentIds: ['doc-a', 'doc-b'],
    run: 1,
  });
});

// When the dataset's configured pipeline is gone, parse-on-creation would
// silently parse nothing, so the hook confirms first and drops the auto-parse
// on "Continue upload".
it('warns and uploads without parsing when the dataset pipeline is missing', async () => {
  mockFetchQuery.mockResolvedValue([]);

  const { result } = renderHook(() => useHandleUploadDocument('canvas-1'));
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: true,
    });
  });

  expect(mockWarning).toHaveBeenCalledTimes(1);
  expect(mockWarning).toHaveBeenCalledWith(
    expect.objectContaining({
      title: 'knowledgeDetails.uploadPipelineDeletedTitle',
      content: 'knowledgeDetails.uploadPipelineDeletedContent',
    }),
  );
  await waitFor(() => expect(mockUpload).toHaveBeenCalledTimes(1));
  await act(async () => {
    await Promise.resolve();
  });
  expect(mockRun).not.toHaveBeenCalled();
});

it('warns when the version list request fails', async () => {
  mockFetchQuery.mockRejectedValue(new Error('request failed'));

  const { result } = renderHook(() => useHandleUploadDocument('canvas-1'));
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: true,
    });
  });

  expect(mockWarning).toHaveBeenCalledTimes(1);
  expect(mockWarning).toHaveBeenCalledWith(
    expect.objectContaining({
      title: 'knowledgeDetails.uploadPipelineDeletedTitle',
    }),
  );
  await waitFor(() => expect(mockUpload).toHaveBeenCalledTimes(1));
  await act(async () => {
    await Promise.resolve();
  });
  expect(mockRun).not.toHaveBeenCalled();
});

it('uploads without a warning when parse-on-creation is off even if the pipeline is missing', async () => {
  mockFetchQuery.mockResolvedValue([]);

  const { result } = renderHook(() => useHandleUploadDocument('canvas-1'));
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: false,
    });
  });

  expect(mockWarning).not.toHaveBeenCalled();
  await waitFor(() => expect(mockUpload).toHaveBeenCalledTimes(1));
});

it('chains the gap warning after the pipeline warning, then uploads without parsing', async () => {
  mockFetchQuery.mockResolvedValue([]);
  mockUploadGaps = [
    { reason: 'unsupportedType', name: 'deck.pptx', fileType: 'PowerPoint' },
  ];
  mockUpload.mockResolvedValue(
    uploadOkResponse([makeDoc({ id: 'doc-deck', name: 'deck.pptx' })]),
  );

  const { result } = renderHook(() => useHandleUploadDocument('canvas-1'));
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'deck.pptx')],
      parseOnCreation: true,
    });
  });

  expect(mockWarning).toHaveBeenCalledTimes(2);
  expect(mockWarning.mock.calls[0][0].title).toBe(
    'knowledgeDetails.uploadPipelineDeletedTitle',
  );
  expect(mockWarning.mock.calls[1][0].title).toBe(
    'knowledgeDetails.uploadUnsupportedTypesTitle',
  );
  await waitFor(() => expect(mockUpload).toHaveBeenCalledTimes(1));
  await act(async () => {
    await Promise.resolve();
  });
  expect(mockRun).not.toHaveBeenCalled();
});

it('does not upload when the pipeline warning is cancelled', async () => {
  mockFetchQuery.mockResolvedValue([]);
  mockAutoConfirmWarning = false;

  const { result } = renderHook(() => useHandleUploadDocument('canvas-1'));
  await act(async () => {
    await result.current.onDocumentUploadOk({
      fileList: [new File(['x'], 'a.pdf')],
      parseOnCreation: true,
    });
  });

  expect(mockWarning).toHaveBeenCalledTimes(1);
  await act(async () => {
    await Promise.resolve();
  });
  expect(mockUpload).not.toHaveBeenCalled();
  expect(mockRun).not.toHaveBeenCalled();
});
