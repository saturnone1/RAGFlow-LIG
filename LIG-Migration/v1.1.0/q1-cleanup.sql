-- Q1(임베딩 모델 전환·색인 세대) 잔여 스키마 정리 스크립트 (MySQL)
-- 실행 시점:
--   1) 배포 전 q1-predeploy-check.sql로 진행 중 전환(waiting/building)이 없음을 확인·취소하고,
--   2) 새 버전(v1.1.0-lig.5+) 배포 및 index_generation > 0 데이터셋 문서 재처리·검색 검증을 마친 뒤,
--   3) MySQL 전체 백업(mysqldump)을 먼저 생성한 상태에서 수동 실행하십시오.
--
-- 백업 예시:
--   mysqldump -u root -p --single-transaction --routines --triggers rag_flow --     > rag_flow_before_q1_cleanup_$(date +%Y%m%d_%H%M%S).sql
--
-- 안전 가드:
--   이 스크립트는 진행 중 전환이나 index_generation > 0 상태가 남아 있는지 먼저 확인합니다.
--   아래 1단계 확인 쿼리에서 0건이 아니면 2단계 DDL을 실행하지 마십시오.

-- [1단계] 최종 사전 확인 (모두 0이어야 안전)
SELECT COUNT(*) AS active_migrations
FROM lig_embedding_migration
WHERE phase IN ('waiting', 'building');

SELECT COUNT(*) AS non_zero_generation_datasets
FROM knowledgebase
WHERE index_generation > 0;

-- [2단계] Q1 전용 테이블 및 컬럼 제거 (멱등 실행 가능)
DROP TABLE IF EXISTS lig_embedding_migration;
DROP TABLE IF EXISTS lig_dataset_mutation;

SET @has_index_gen := (
  SELECT COUNT(*)
  FROM information_schema.columns
  WHERE table_schema = DATABASE()
    AND table_name = 'knowledgebase'
    AND column_name = 'index_generation'
);
SET @drop_col_sql := IF(
  @has_index_gen > 0,
  'ALTER TABLE knowledgebase DROP COLUMN index_generation',
  'SELECT ''knowledgebase.index_generation already absent'' AS info'
);
PREPARE stmt FROM @drop_col_sql;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

-- [3단계] 정리 결과 확인 (모두 0행이어야 완료)
SELECT table_name
FROM information_schema.tables
WHERE table_schema = DATABASE()
  AND table_name IN ('lig_embedding_migration', 'lig_dataset_mutation');

SELECT column_name
FROM information_schema.columns
WHERE table_schema = DATABASE()
  AND table_name = 'knowledgebase'
  AND column_name = 'index_generation';

-- [롤백 안내]
--   v1.1.0-lig.4 이하로 되돌려야 한다면 2단계 실행 전 만든 mysqldump 백업으로 복원하십시오.
--   (빈 스키마만 복구해야 하는 경우 구버전 서버 기동 시 --migrate/AutoMigrate가 컬럼·테이블을 다시 생성합니다.)
