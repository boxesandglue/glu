-- A module of the letterhead package, found through the package
-- directory that glu puts in front of package.path.
return {
  sender = function(company, city)
    return company .. " · " .. city
  end,
}
