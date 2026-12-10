package runtime

import "testing"

func TestLinuxTowerName(t *testing.T) {
	for _,tc:=range []struct{id,want string;bad bool}{
		{id:"123e4567-e89b-12d3-a456-426614174000",want:"cxvi-123e4567-e89b-12d3-a456-426614174000"},
		{id:"bad id",bad:true},
		{id:"",bad:true},
	} {
		got,err:=LinuxTowerName(tc.id)
		if tc.bad {if err==nil{t.Errorf("expected %q to be rejected",tc.id)};continue}
		if err!=nil{t.Fatalf("valid id rejected: %v",err)}
		if got!=tc.want{t.Errorf("got %q, want %q",got,tc.want)}
	}
}

func TestLinuxTowerNameRejectsTooLongID(t *testing.T) {
	if _,err:=LinuxTowerName("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");err==nil {
		t.Fatal("expected long tower id to be rejected")
	}
}
