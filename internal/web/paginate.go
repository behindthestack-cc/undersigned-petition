package web

// Pagination holds computed pagination values for a paginated list.
type Pagination struct {
	Page       int
	PrevPage   int
	NextPage   int
	TotalPages int
	PerPage    int
}

// paginate computes pagination for a list of total items at the given page with perPage items per page.
// page is clamped to a minimum of 1. TotalPages is floored at 1. NextPage is 0 when there is no next page.
func paginate(total, page, perPage int) Pagination {
	if page < 1 {
		page = 1
	}
	totalPages := (total + perPage - 1) / perPage
	if totalPages < 1 {
		totalPages = 1
	}
	prevPage := page - 1
	nextPage := page + 1
	if nextPage > totalPages {
		nextPage = 0
	}
	return Pagination{
		Page:       page,
		PrevPage:   prevPage,
		NextPage:   nextPage,
		TotalPages: totalPages,
		PerPage:    perPage,
	}
}
