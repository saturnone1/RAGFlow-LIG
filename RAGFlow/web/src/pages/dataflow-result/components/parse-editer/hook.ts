import { useEffect, useRef, useState } from 'react';
import { IJsonContainerProps, IObjContainerProps } from './interface';

export const useParserInit = <
  T extends
    | IJsonContainerProps['initialValue']
    | IObjContainerProps['initialValue'],
>({
  initialValue,
}: {
  initialValue: T;
}) => {
  const [content, setContent] = useState<T>(initialValue);

  useEffect(() => {
    setContent(initialValue);
  }, [initialValue]);

  const [activeEditIndex, setActiveEditIndex] = useState<number | undefined>(
    undefined,
  );
  const editDivRef = useRef<HTMLDivElement>(null);

  return {
    content,
    setContent,
    activeEditIndex,
    setActiveEditIndex,
    editDivRef,
  };
};
