package people_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBioDataAndDependants(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, nil)
	id := str(e, "id")

	// save personal, health, origin and next of kin fields
	r := send(t, "PATCH", hr, "/admin/people/"+id+"/profile", map[string]any{
		"gender": "female", "marital_status": "married", "nationality": "ng", "state_of_origin": "Ogun", "lga": "Abeokuta South",
		"blood_group": "O+", "genotype": "AS", "alternate_phone": "+2348055550101", "city": "Lagos", "state": "Lagos", "country_of_residence": "NG",
		"next_of_kin_name": "Ada Obi", "next_of_kin_relationship": "Sister", "next_of_kin_phone": "+2348055550102", "next_of_kin_address": "12 Allen Avenue, Ikeja",
	})
	require.Equal(t, 200, r.Status, string(r.Body))
	d := get(t, hr, "/admin/people/"+id)
	require.Equal(t, 200, d.Status, string(d.Body))
	o := d.Data()["overview"].(map[string]any)
	require.Equal(t, "female", o["gender"])
	require.Equal(t, "NG", o["nationality"], "country codes are upper cased")
	require.Equal(t, "O+", o["blood_group"])
	require.Equal(t, "AS", o["genotype"])
	require.Equal(t, "Ada Obi", o["next_of_kin_name"])

	// clearing a field works
	require.Equal(t, 200, send(t, "PATCH", hr, "/admin/people/"+id+"/profile", map[string]any{"lga": ""}).Status)
	o = get(t, hr, "/admin/people/"+id).Data()["overview"].(map[string]any)
	require.Equal(t, "", o["lga"])
	require.Equal(t, "Ogun", o["state_of_origin"])

	// bad values
	for _, b := range []map[string]any{
		{"gender": "robot"}, {"blood_group": "Z+"}, {"genotype": "XX"}, {"marital_status": "complicated"},
		{"nationality": "NGA"}, {"next_of_kin_phone": "call me"}, {"alternate_phone": "x"},
	} {
		require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+id+"/profile", b).Status, "%v", b)
	}

	// employees cannot write someone else's bio data
	require.Contains(t, []int{403, 404}, send(t, "PATCH", empTok(t), "/admin/people/"+id+"/profile", map[string]any{"gender": "male"}).Status)

	// dependants
	a := send(t, "POST", hr, "/admin/people/"+id+"/dependants", map[string]any{"full_name": "Tobi Obi", "relationship": "child", "date_of_birth": "2018-04-02", "gender": "male"})
	require.Equal(t, 201, a.Status, string(a.Body))
	list := get(t, hr, "/admin/people/"+id).Data()["dependants"].([]any)
	require.Len(t, list, 1)
	dep := list[0].(map[string]any)
	require.Equal(t, "Tobi Obi", dep["full_name"])
	require.Equal(t, "2018-04-02", dep["date_of_birth"])
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+id+"/dependants", map[string]any{"full_name": "X", "relationship": "cousin"}).Status)
	require.Equal(t, 422, send(t, "POST", hr, "/admin/people/"+id+"/dependants", map[string]any{"full_name": "X", "relationship": "child", "date_of_birth": "2999-01-01"}).Status)
	require.Equal(t, 204, send(t, "DELETE", hr, "/admin/people/"+id+"/dependants/"+str(dep, "id"), nil).Status)
	require.Equal(t, 404, send(t, "DELETE", hr, "/admin/people/"+id+"/dependants/"+str(dep, "id"), nil).Status)
	require.Len(t, get(t, hr, "/admin/people/"+id).Data()["dependants"].([]any), 0)
}
