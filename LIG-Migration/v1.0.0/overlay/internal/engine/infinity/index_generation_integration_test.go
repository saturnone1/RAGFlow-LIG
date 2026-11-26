//go:build integration

package infinity

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
)

func TestDatasetGenerationStoresStayIndependent(t *testing.T) {
	if !strings.HasPrefix(os.Getenv("LIG_TEST_PROJECT"), "lig-v1-recovery-") {
		t.Skip("select the isolated recovery stack")
	}
	if err := common.InitLogger("error", common.FileOutput{}, "index_generation_fixture"); err != nil {
		t.Fatal(err)
	}
	ctx, eng := newTestEngine(t)
	tenant := fmt.Sprintf("index_context_%d", time.Now().UnixNano())
	dataset := "public_fixture"
	base := "ragflow_" + tenant
	old := types.DatasetIndexSnapshot{DatasetID: dataset, TenantID: tenant, EmbeddingID: "two-dim"}
	next := old
	next.Generation, next.EmbeddingID = 1, "three-dim"
	oldContext, err := types.WithDatasetIndexSnapshots(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	newContext, err := types.WithDatasetIndexSnapshots(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	for _, snapshot := range []types.DatasetIndexSnapshot{old, next} {
		t.Cleanup(func() {
			cleanup, _ := types.WithDatasetIndexSnapshots(context.Background(), snapshot)
			if err := eng.DropChunkStore(cleanup, base, dataset); err != nil {
				t.Errorf("fixture cleanup: %v", err)
			}
		})
	}
	for _, test := range []struct {
		ctx    context.Context
		dim    int
		text   string
		vector []float64
	}{{oldContext, 2, "old generation", []float64{1, 0}}, {newContext, 3, "new generation", []float64{1, 0, 0}}} {
		chunk := map[string]interface{}{"id": "same-logical-chunk", "doc_id": "public-doc", "kb_id": dataset,
			"content_with_weight": test.text, "content_ltks": test.text, "content_sm_ltks": test.text,
			"available_int": 1, fmt.Sprintf("q_%d_vec", test.dim): test.vector}
		// Exercise implicit store creation as well as insertion, not just table-name formatting.
		if _, err := eng.InsertChunks(test.ctx, []map[string]interface{}{chunk}, base, dataset, "English"); err != nil {
			t.Fatal(err)
		}
		value, err := eng.GetChunk(test.ctx, base, "same-logical-chunk", []string{dataset})
		if err != nil || value == nil || value.(map[string]interface{})["content_with_weight"] != test.text {
			t.Fatalf("generation read: value=%v err=%v", value, err)
		}
		result, err := eng.Search(test.ctx, &types.SearchRequest{IndexNames: []string{base}, KbIDs: []string{dataset},
			Limit: 10, SelectFields: []string{"id", "content_with_weight"}})
		if err != nil || result.Total != 1 || result.Chunks[0]["content_with_weight"] != test.text {
			t.Fatalf("generation search: result=%v err=%v", result, err)
		}
	}
	if err := eng.UpdateChunks(newContext, map[string]interface{}{"id": "same-logical-chunk"},
		map[string]interface{}{"content_with_weight": "updated new generation"}, base, dataset); err != nil {
		t.Fatal(err)
	}
	oldValue, err := eng.GetChunk(oldContext, base, "same-logical-chunk", []string{dataset})
	if err != nil || oldValue.(map[string]interface{})["content_with_weight"] != "old generation" {
		t.Fatalf("new-generation update modified old data: %v %v", oldValue, err)
	}
	deleted, err := eng.DeleteChunks(newContext, map[string]interface{}{"id": "same-logical-chunk"}, base, dataset)
	if err != nil || deleted != 1 {
		t.Fatalf("new-generation deletion: %d %v", deleted, err)
	}
	if value, err := eng.GetChunk(oldContext, base, "same-logical-chunk", []string{dataset}); err != nil || value == nil {
		t.Fatalf("new-generation deletion removed old chunk: %v", err)
	}
	if err := eng.DropChunkStore(newContext, base, dataset); err != nil {
		t.Fatal(err)
	}
	if exists, err := eng.ChunkStoreExists(oldContext, base, dataset); err != nil || !exists {
		t.Fatalf("dropping candidate removed active generation: %v", err)
	}
	if exists, err := eng.ChunkStoreExists(newContext, base, dataset); err != nil || exists {
		t.Fatalf("candidate was not dropped: %v", err)
	}
}

func TestStoredChunkCopyPreservesPhysicalMetadata(t *testing.T) {
	if !strings.HasPrefix(os.Getenv("LIG_TEST_PROJECT"), "lig-v1-recovery-") { t.Skip("select isolated stack") }
	if err:=common.InitLogger("error",common.FileOutput{},"stored_copy_fixture");err!=nil{t.Fatal(err)}
	ctx, eng := newTestEngine(t)
	tenant := fmt.Sprintf("stored_copy_%d",time.Now().UnixNano())
	dataset,base := "public_fixture","ragflow_"+tenant
	source:=types.DatasetIndexSnapshot{DatasetID:dataset,TenantID:tenant}
	target:=source
	target.Generation=1
	sourceCtx,_:=types.WithDatasetIndexSnapshots(ctx,source)
	targetCtx,_:=types.WithDatasetIndexSnapshots(ctx,target)
	t.Cleanup(func(){_ = eng.DropChunkStore(sourceCtx,base,dataset); _ = eng.DropChunkStore(targetCtx,base,dataset)})
	row:=map[string]any{"id":"stable-id","doc_id":"public-doc","content_with_weight":"공개 시험",
		"docnm_kwd":"fixture.pdf","position_int":[][]int{{1,2,3,4,5}},"available_int":0,
		"q_2_vec":[]float64{1,2},"tag_feas":map[string]float64{"public":1},"authors_tks":""}
	if _,err:=eng.InsertChunks(sourceCtx,[]map[string]any{row},base,dataset,"English");err!=nil{t.Fatal(err)}
	query:=&types.SearchRequest{IndexNames:[]string{base},KbIDs:[]string{dataset},SelectFields:[]string{"*"},Limit:10,IncludeUnavailable:true,StoredRows:true}
	before,err:=eng.Search(sourceCtx,query)
	if err!=nil||len(before.Chunks)!=1{t.Fatalf("source scan: %v",err)}
	if _,exists:=before.Chunks[0]["content_with_weight"];exists{t.Fatal("stored scan added retrieval aliases")}
	t.Logf("Stored timestamp representation: %T %v",before.Chunks[0]["create_time"],before.Chunks[0]["create_time"])
	copyRow:=make(map[string]any,len(before.Chunks[0]))
	for key,value:=range before.Chunks[0]{if key!="q_2_vec"{copyRow[key]=value}}
	copyRow["q_3_vec"]=[]float64{1,2,3}
	if err:=eng.CreateChunkStore(targetCtx,base,dataset,3,"naive","English");err!=nil{t.Fatal(err)}
	if _,err:=eng.InsertStoredChunks(targetCtx,[]map[string]any{copyRow},base,dataset,"English");err!=nil{t.Fatal(err)}
	after,err:=eng.Search(targetCtx,query)
	if err!=nil||len(after.Chunks)!=1{t.Fatalf("candidate scan: %v",err)}
	delete(before.Chunks[0],"q_2_vec")
	delete(after.Chunks[0],"q_3_vec")
	if !reflect.DeepEqual(before.Chunks[0],after.Chunks[0]){
		for key,value:=range before.Chunks[0]{if !reflect.DeepEqual(value,after.Chunks[0][key]){t.Errorf("metadata changed %s: %v -> %v",key,value,after.Chunks[0][key])}}
		t.Fatal("stored metadata was not preserved")
	}
}
