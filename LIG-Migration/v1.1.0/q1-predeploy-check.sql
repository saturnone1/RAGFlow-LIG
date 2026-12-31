-- Q1(임베딩 모델 전환·색인 세대) 제거 배포 전 읽기 전용 확인 쿼리 (MySQL)
-- 대상 DB: rag_flow
-- 주의: 이 스크립트는 SELECT/SHOW만 수행하며 데이터를 변경하지 않습니다.

-- 1. Q1 잔여 테이블 및 컬럼 존재 여부 확인
SELECT table_name
FROM information_schema.tables
WHERE table_schema = DATABASE()
  AND table_name IN ('lig_embedding_migration', 'lig_dataset_mutation')
ORDER BY table_name;

SELECT column_name, column_type, column_default
FROM information_schema.columns
WHERE table_schema = DATABASE()
  AND table_name = 'knowledgebase'
  AND column_name = 'index_generation';

-- 2. 색인 세대가 0보다 큰 데이터셋 확인
--    결과가 있으면 새 버전(v1.1.0-lig.5+) 배포 후 해당 데이터셋 문서를 재처리(재파싱)해야 합니다.
--    (knowledgebase.index_generation 컬럼이 없는 신규 설치라면 이 쿼리는 오류가 나며 영향 없음)
SELECT id, name, tenant_id, embd_id, index_generation
FROM knowledgebase
WHERE index_generation > 0
ORDER BY id;

-- 3. 진행 중(waiting/building) 임베딩 전환 작업 확인
--    결과가 있으면 업그레이드 전에 기존 버전 UI/API에서 전환을 먼저 취소하십시오.
--    (lig_embedding_migration 테이블이 없는 신규 설치라면 이 쿼리는 오류가 나며 영향 없음)
SELECT id, dataset_id, phase, target_embedding_id, target_generation, updated_at
FROM lig_embedding_migration
WHERE phase IN ('waiting', 'building')
ORDER BY updated_at DESC;

-- 4. Q1 관련 테이블 전체 행 수 요약
SELECT 'lig_embedding_migration' AS tbl, COUNT(*) AS row_count FROM lig_embedding_migration
UNION ALL
SELECT 'lig_dataset_mutation' AS tbl, COUNT(*) AS row_count FROM lig_dataset_mutation;
